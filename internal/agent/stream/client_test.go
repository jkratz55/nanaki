package stream

import (
	"context"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
)

const testInterval = 15 * time.Second

// fakePortal hands the streams that Agents open to the test.
type fakePortal struct {
	agentpb.UnimplementedAgentHubServer
	calls       chan *call
	connections atomic.Int32
}

// Connect serves a stream until the test finishes it.
func (p *fakePortal) Connect(stream grpc.BidiStreamingServer[agentpb.AgentMessage, agentpb.PortalMessage]) error {
	p.connections.Add(1)
	c := &call{stream: stream, finish: make(chan error)}
	select {
	case p.calls <- c:
	case <-stream.Context().Done():
		return nil
	}
	select {
	case err := <-c.finish:
		return err
	case <-stream.Context().Done():
		return nil
	}
}

// call is the Portal's end of one stream.
type call struct {
	stream   grpc.BidiStreamingServer[agentpb.AgentMessage, agentpb.PortalMessage]
	finish   chan error
	messages []*agentpb.AgentMessage // all so far
}

// expect receives a number of messages.
func (c *call) expect(t *testing.T, number int) (descriptions []string) {
	t.Helper()
	for range number {
		message, err := c.stream.Recv()
		require.NoError(t, err)
		c.messages = append(c.messages, message)
		descriptions = append(descriptions, describe(message))
	}
	return descriptions
}

func (c *call) send(t *testing.T, message *agentpb.PortalMessage) {
	t.Helper()
	require.NoError(t, c.stream.Send(message))
}

func (c *call) sayGoodbye(t *testing.T, reason agentpb.Goodbye_Reason) {
	t.Helper()
	c.send(t, &agentpb.PortalMessage{Body: &agentpb.PortalMessage_Goodbye{Goodbye: &agentpb.Goodbye{Reason: reason, Message: "bye"}}})
}

type fakeInventory struct{ instances []*agentpb.Instance }

func (i *fakeInventory) Instances() []*agentpb.Instance { return i.instances }

type fakeSampler struct{ intervals chan time.Duration }

func (s *fakeSampler) SetInterval(interval time.Duration) { s.intervals <- interval }

// fakeCommands writes down what it is told.
type fakeCommands struct {
	handled   chan string
	uncertain chan time.Time
}

func (c *fakeCommands) Handle(_ context.Context, command *agentpb.Command) {
	c.handled <- command.GetId()
}

func (c *fakeCommands) Resend(_ context.Context, t time.Time) { c.uncertain <- t }

// testAgent is a running Client and the Portal it connects to. It must be made in a
// synctest bubble.
type testAgent struct {
	*Client
	portal    *fakePortal
	inventory *fakeInventory
	sampler   *fakeSampler
	commands  *fakeCommands
	logs      *observer.ObservedLogs
	tokenFile string
}

func newTestAgent(t *testing.T) *testAgent {
	t.Helper()
	listener := bufconn.Listen(64 << 10)
	portal := &fakePortal{calls: make(chan *call, 1)}
	server := grpc.NewServer()
	agentpb.RegisterAgentHubServer(server, portal)
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = server.Serve(listener)
	}()

	core, logs := observer.New(zap.DebugLevel)
	a := &testAgent{
		portal: portal, inventory: &fakeInventory{}, sampler: &fakeSampler{make(chan time.Duration, 9)},
		commands: &fakeCommands{handled: make(chan string, 9), uncertain: make(chan time.Time, 9)},
		logs:     logs, tokenFile: filepath.Join(t.TempDir(), "token"),
	}
	require.NoError(t, os.WriteFile(a.tokenFile, []byte("nnk_first\n"), 0o600))
	registry := prometheus.NewRegistry()
	settings := config.PortalConfig{Address: "127.0.0.1:9090", TokenFile: a.tokenFile}
	a.Client = NewClient(settings, &agentpb.Hello{ClusterName: "prod-east"}, Dependencies{
		Outbox: NewOutbox(registry), Inventory: a.inventory, Sampler: a.sampler, Commands: a.commands, Metrics: registry, Logger: zap.New(core),
	})
	a.dialOptions = []grpc.DialOption{grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
		return listener.DialContext(ctx)
	})}
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		a.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-stopped
		server.Stop()
		<-served
	})
	return a
}

// answer waits for the Agent to connect and receives its Hello.
func (a *testAgent) answer(t *testing.T) *call {
	t.Helper()
	c := <-a.portal.calls
	require.Equal(t, []string{"hello"}, c.expect(t, 1))
	return c
}

// accept waits for the Agent to connect and welcomes it.
func (a *testAgent) accept(t *testing.T) *call {
	t.Helper()
	c := a.answer(t)
	c.send(t, &agentpb.PortalMessage{Body: &agentpb.PortalMessage_Welcome{Welcome: &agentpb.Welcome{
		ClusterId: "1", HeartbeatInterval: durationpb.New(testInterval), MetricsInterval: durationpb.New(3 * testInterval),
	}}})
	return c
}

func errorField(err error) zap.Field { return zap.Error(err) }

func TestClient_Run_IntroducesItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		first := a.accept(t)
		first.expect(t, 2)
		assert.Equal(t, 1.0, testutil.ToFloat64(a.metrics.connected))
		assert.Equal(t, 3*testInterval, <-a.sampler.intervals)
		assert.Zero(t, testutil.ToFloat64(a.metrics.reconnects))
		assert.Equal(t, []string{"Bearer nnk_first"}, metadata.ValueFromIncomingContext(first.stream.Context(), "authorization"))
		hello := first.messages[0].GetHello()
		assert.EqualValues(t, 1, hello.GetProtocolVersion())
		assert.Equal(t, "prod-east", hello.GetClusterName())
		assert.NoError(t, uuid.Validate(hello.GetSessionId()))

		// A new token is used the next time. The process is the same one.
		require.NoError(t, os.WriteFile(a.tokenFile, []byte("nnk_second"), 0o600))
		first.finish <- status.Error(codes.Unavailable, "restarting")
		second := a.answer(t)
		assert.Zero(t, testutil.ToFloat64(a.metrics.connected))
		assert.Equal(t, 1.0, testutil.ToFloat64(a.metrics.reconnects))
		assert.Equal(t, []string{"Bearer nnk_second"}, metadata.ValueFromIncomingContext(second.stream.Context(), "authorization"))
		assert.Equal(t, hello.GetSessionId(), second.messages[0].GetHello().GetSessionId())
		assert.EqualValues(t, 1, second.messages[0].GetSeq())
		assert.Equal(t, 1, a.logs.FilterMessage("not connected to the portal").Len())
		for _, entry := range a.logs.All() {
			assert.NotContains(t, entry.ContextMap(), "nnk_")
		}
	})
}

func TestClient_Run_WaitsLongerAfterEveryFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		for _, seconds := range []int{1, 2, 4, 8} {
			c := a.accept(t)
			c.sayGoodbye(t, agentpb.Goodbye_REASON_SUPERSEDED)
			<-c.stream.Context().Done()
			start := time.Now()
			a.portal.calls <- <-a.portal.calls // Wait for the next one, but leave it to the next round.
			assertAbout(t, time.Duration(seconds)*time.Second, time.Since(start))
		}
	})
}

func TestClient_Run_ComesBackQuicklyWhenAReplicaStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		for range 5 {
			c := a.accept(t)
			c.sayGoodbye(t, agentpb.Goodbye_REASON_SHUTTING_DOWN)
			<-c.stream.Context().Done()
			start := time.Now()
			a.portal.calls <- <-a.portal.calls
			assertAbout(t, minPause, time.Since(start))
		}
	})
}

func TestClient_Run_GivesUpOnAPortalThatDoesNotWelcomeIt(t *testing.T) {
	tests := []struct {
		name   string
		answer func(t *testing.T, c *call)
		want   string
	}{
		{"silence", func(*testing.T, *call) {}, errNoWelcome.Error()},
		{"goodbye", func(t *testing.T, c *call) { c.sayGoodbye(t, agentpb.Goodbye_REASON_UNSUPPORTED_PROTOCOL) }, "UNSUPPORTED_PROTOCOL"},
		{"refusal", func(_ *testing.T, c *call) { c.finish <- status.Error(codes.PermissionDenied, "wrong cluster") }, "wrong cluster"},
		{"something else", func(t *testing.T, c *call) {
			c.send(t, &agentpb.PortalMessage{Body: &agentpb.PortalMessage_HeartbeatAck{HeartbeatAck: &agentpb.HeartbeatAck{}}})
		}, "did not say Welcome"},
		{"no interval", func(t *testing.T, c *call) {
			c.send(t, &agentpb.PortalMessage{Body: &agentpb.PortalMessage_Welcome{Welcome: &agentpb.Welcome{}}})
		}, "did not say Welcome"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newTestAgent(t)
				tt.answer(t, a.answer(t))
				a.answer(t)
				entries := a.logs.FilterMessage("not connected to the portal").All()
				require.Len(t, entries, 1)
				assert.Contains(t, entries[0].ContextMap()["error"], tt.want)
				assert.Zero(t, testutil.ToFloat64(a.metrics.connected))
			})
		})
	}
}

func TestClient_Dial_ChecksTheCertificate(t *testing.T) {
	// It speaks HTTP/2 but not gRPC, so that even a good connection ends in an error.
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ErrorLog = zap.NewStdLog(zap.NewNop())
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	directory := t.TempDir()
	authority, garbage := filepath.Join(directory, "ca.pem"), filepath.Join(directory, "garbage.pem")
	tokenFile := filepath.Join(directory, "token")
	require.NoError(t, os.WriteFile(tokenFile, []byte("nnk_first"), 0o600))
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	require.NoError(t, os.WriteFile(authority, certificate, 0o600))
	require.NoError(t, os.WriteFile(garbage, []byte("garbage"), 0o600))

	tests := []struct {
		name      string
		settings  config.TLSConfig
		wantError string
	}{
		{"trusted", config.TLSConfig{Enabled: true, CAFile: authority}, "404"},
		{"unknown authority", config.TLSConfig{Enabled: true}, "certificate"},
		{"other name", config.TLSConfig{Enabled: true, CAFile: authority, ServerName: "nanaki.test"}, "nanaki.test"},
		{"missing file", config.TLSConfig{Enabled: true, CAFile: "/missing.pem"}, "read portal.tls.caFile"},
		{"no certificate", config.TLSConfig{Enabled: true, CAFile: garbage}, "contains no certificate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{settings: config.PortalConfig{Address: server.Listener.Addr().String(), TokenFile: tokenFile, TLS: tt.settings}}
			ctx, end := context.WithCancelCause(t.Context())
			defer end(nil)
			connection, stream, err := c.dial(ctx, end)
			if connection != nil {
				defer func() { _ = connection.Close() }()
			}
			if err == nil {
				_, err = stream.Recv()
			}
			assert.ErrorContains(t, err, tt.wantError)
		})
	}
}

func TestClient_ReadToken(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	c := &Client{settings: config.PortalConfig{TokenFile: file}}
	_, err := c.readToken()
	require.ErrorContains(t, err, "read the cluster token")
	require.NoError(t, os.WriteFile(file, []byte(" \n"), 0o600))
	_, err = c.readToken()
	assert.ErrorContains(t, err, "contains no cluster token")
}

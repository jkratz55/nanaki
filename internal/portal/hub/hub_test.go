package hub

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/operations"
	"github.com/jkratz55/nanaki/internal/secret"
)

// replica is a running Hub with what it needs from the rest of the Portal.
type replica struct {
	*Hub
	broker *events.Broker
	stop   func() // returns when the Hub has stopped
}

// replicaOptions says in what a replica differs from a normal one.
type replicaOptions struct {
	trustedProxies []string
	deaf           bool // hears nothing from other replicas
	agents         func(*config.AgentsConfig)
	tls            config.GRPCTLSConfig
	helloTimeout   time.Duration
	recordInterval time.Duration
	claimInterval  time.Duration
}

func startReplica(t *testing.T, store *db.Store, options replicaOptions) *replica {
	t.Helper()
	settings := config.Default()
	settings.HTTP.TrustedProxyCIDRs = options.trustedProxies
	settings.GRPC = config.GRPCConfig{Address: "127.0.0.1:0", TLS: options.tls}
	if options.agents != nil {
		options.agents(&settings.Agents)
	}
	logger := zaptest.NewLogger(t)
	registry := prometheus.NewRegistry()
	h, err := New(t.Context(), settings, Dependencies{
		Store: store, Operations: operations.NewTracker(store, settings.Operations, registry, logger),
		ReplicaID: uuid.NewString(), Metrics: registry, Logger: logger,
	})
	require.NoError(t, err)
	h.claimInterval = time.Hour // Unless a test wants it, sessions look for operations only on request.
	if options.claimInterval > 0 {
		h.claimInterval = options.claimInterval
	}
	h.recordInterval = options.recordInterval
	if options.helloTimeout > 0 {
		h.helloTimeout = options.helloTimeout
	}
	r := &replica{Hub: h, broker: events.NewBroker()}
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		assert.NoError(t, h.Run(ctx))
	}()
	r.stop = func() {
		cancel()
		<-stopped
	}
	t.Cleanup(r.stop)
	if options.deaf {
		return r
	}
	listener := events.NewListener(store.Connect, r.broker, logger)
	listener.Handle(events.ChannelEvents, h.HandleEvent)
	listener.Handle(events.ChannelOps, h.HandleOperations)
	listening, stopListening := context.WithCancel(t.Context())
	silent := make(chan struct{})
	go func() {
		defer close(silent)
		listener.Run(listening)
	}()
	t.Cleanup(func() {
		stopListening()
		<-silent
	})
	require.Eventually(t, listener.Connected, 10*time.Second, 5*time.Millisecond)
	return r
}

// testCluster is a cluster with a token.
type testCluster struct {
	store   *db.Store
	id      string
	name    string
	tokenID string
	token   secret.Value
}

func newCluster(t *testing.T, store *db.Store, name string) testCluster {
	t.Helper()
	c := testCluster{store: store, name: name}
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		row, err := catalog.CreateCluster(t.Context(), tx, audit.Source{}, catalog.ClusterInput{Name: &name, DisplayName: &name})
		if err != nil {
			return err
		}
		token, value, err := catalog.CreateClusterToken(t.Context(), tx, audit.Source{}, row.ID, "Agent")
		c.id, c.tokenID, c.token = row.ID, token.ID, value
		return err
	}))
	return c
}

func (c testCluster) row(t *testing.T) dbgen.Cluster {
	t.Helper()
	rows, err := c.store.ListClusters(t.Context(), &c.id)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	return rows[0].Cluster
}

func (c testCluster) execute(t *testing.T, statement string) {
	t.Helper()
	connection, err := c.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	_, err = connection.Exec(t.Context(), statement)
	require.NoError(t, err)
}

func (c testCluster) revoke(t *testing.T) {
	t.Helper()
	require.NoError(t, c.store.WithTx(t.Context(), func(tx *db.Tx) error {
		return catalog.RevokeClusterToken(t.Context(), tx, audit.Source{}, c.id, c.tokenID)
	}))
}

func (c testCluster) requireDisconnected(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool { return !c.row(t).Connected }, 10*time.Second, 5*time.Millisecond)
	assert.NotNil(t, c.row(t).DisconnectedAt)
}

// statuses returns the status of the instances by name.
func (c testCluster) statuses(t *testing.T) map[string]string {
	t.Helper()
	rows, err := c.store.ListInstances(t.Context(), dbgen.ListInstancesParams{
		Everything: true, IncludeDeleted: true, ClusterID: &c.id, MaxRows: 100,
	})
	require.NoError(t, err)
	found := map[string]string{}
	for _, row := range rows {
		found[row.Instance.Name] = row.Instance.Status
	}
	return found
}

// queue creates an operation on an instance that the Agent has reported.
func (c testCluster) queue(t *testing.T, instance string) (id string) {
	t.Helper()
	rows, err := c.store.ListInstances(t.Context(), dbgen.ListInstancesParams{Everything: true, ClusterID: &c.id, MaxRows: 100})
	require.NoError(t, err)
	for _, row := range rows {
		if row.Instance.Name != instance {
			continue
		}
		require.NoError(t, c.store.WithTx(t.Context(), func(tx *db.Tx) error {
			created, err := operations.Create(t.Context(), tx, audit.Source{}, row.Instance.ID, operations.Request{Kind: engine.OperationRestart})
			id = created.ID
			return err
		}))
		return id
	}
	require.Fail(t, "no such instance")
	return ""
}

func (c testCluster) operation(t *testing.T, id string) dbgen.Operation {
	t.Helper()
	row, err := c.store.GetOperation(t.Context(), id)
	require.NoError(t, err)
	return row.Operation
}

func (c testCluster) hello() *agentpb.Hello {
	return &agentpb.Hello{
		ProtocolVersion: 1, ClusterName: c.name, SessionId: uuid.NewString(), AgentVersion: "1.2.3", KubernetesVersion: "v1.37.0",
		Capabilities: &agentpb.AgentCapabilities{DragonflyCrd: true},
	}
}

// fakeAgent is an Agent's end of a stream.
type fakeAgent struct {
	stream   grpc.BidiStreamingClient[agentpb.AgentMessage, agentpb.PortalMessage]
	cut      func() // breaks the connection
	sequence uint64
}

func dial(t *testing.T, r *replica, authorization ...string) *fakeAgent {
	t.Helper()
	return dialWith(t, r, insecure.NewCredentials(), authorization...)
}

func dialWith(t *testing.T, r *replica, encryption credentials.TransportCredentials, authorization ...string) *fakeAgent {
	t.Helper()
	return dialFrom(t.Context(), t, r, encryption, authorization...)
}

func dialFrom(
	ctx context.Context, t *testing.T, r *replica, encryption credentials.TransportCredentials, authorization ...string,
) *fakeAgent {
	t.Helper()
	connection, err := grpc.NewClient(r.Address(), grpc.WithTransportCredentials(encryption))
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	for _, value := range authorization {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", value)
	}
	stream, err := agentpb.NewAgentHubClient(connection).Connect(ctx)
	require.NoError(t, err)
	return &fakeAgent{stream: stream, cut: func() { _ = connection.Close() }}
}

// connect opens a session that the Portal is expected to accept.
func (c testCluster) connect(t *testing.T, r *replica) *fakeAgent {
	t.Helper()
	a := dial(t, r, "Bearer "+c.token.Reveal())
	a.introduce(t, c.hello())
	require.NotNil(t, a.receive(t).GetWelcome())
	return a
}

func (a *fakeAgent) send(t *testing.T, message *agentpb.AgentMessage) {
	t.Helper()
	a.sequence++
	message.Seq = a.sequence
	require.NoError(t, a.stream.Send(message))
}

func (a *fakeAgent) introduce(t *testing.T, hello *agentpb.Hello) {
	t.Helper()
	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_Hello{Hello: hello}})
}

func (a *fakeAgent) beat(t *testing.T) {
	t.Helper()
	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_Heartbeat{Heartbeat: &agentpb.Heartbeat{}}})
}

// sendSnapshot sends all of one, but claims a number of instances.
func (a *fakeAgent) sendSnapshot(t *testing.T, claimed uint32, names ...string) {
	t.Helper()
	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_SnapshotBegin{SnapshotBegin: &agentpb.SnapshotBegin{SnapshotId: "s"}}})
	for _, name := range names {
		a.send(t, newUpdate(name, "s"))
	}
	a.send(t, newSnapshotEnd("s", claimed))
}

// settle waits until the Portal has handled everything that was sent.
func (a *fakeAgent) settle(t *testing.T) {
	t.Helper()
	a.beat(t)
	require.NotNil(t, a.receive(t).GetHeartbeatAck())
}

func (a *fakeAgent) receive(t *testing.T) *agentpb.PortalMessage {
	t.Helper()
	message, err := a.stream.Recv()
	require.NoError(t, err)
	return message
}

// requireEnd receives the end of the stream. A reason means that a goodbye is expected.
func (a *fakeAgent) requireEnd(t *testing.T, code codes.Code, reason agentpb.Goodbye_Reason) {
	t.Helper()
	if reason != agentpb.Goodbye_REASON_UNSPECIFIED {
		goodbye := a.receive(t).GetGoodbye()
		require.Equal(t, reason, goodbye.GetReason())
		assert.NotEmpty(t, goodbye.GetMessage())
	}
	_, err := a.stream.Recv()
	require.Equal(t, code, status.Code(err), err)
}

func TestHub_Connect(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{})
	subscription := r.broker.Subscribe()
	defer subscription.Close()
	a := dial(t, r, "Bearer "+cluster.token.Reveal())
	hello := cluster.hello()
	a.introduce(t, hello)

	welcome := a.receive(t).GetWelcome()
	assert.Equal(t, cluster.id, welcome.GetClusterId())
	assert.Equal(t, 15*time.Second, welcome.GetHeartbeatInterval().AsDuration())
	assert.Equal(t, 30*time.Second, welcome.GetMetricsInterval().AsDuration())
	assert.WithinDuration(t, time.Now(), welcome.GetServerTime().AsTime(), time.Minute)
	event := <-subscription.Events()
	assert.Equal(t, events.Event{Type: events.ClusterUpdated, ID: cluster.id, ClusterID: cluster.id}, event)

	row := cluster.row(t)
	assert.True(t, row.Connected)
	assert.Equal(t, hello.GetSessionId(), *row.SessionID)
	assert.Equal(t, r.replicaID, *row.ConnectedReplica)
	assert.Equal(t, "1.2.3", *row.AgentVersion)
	assert.Equal(t, "v1.37.0", *row.KubernetesVersion)
	assert.JSONEq(t, `{"redisInstanceCrd":false,"dragonflyCrd":true,"certManagerCrd":false,"watchNamespaces":[]}`, string(row.Capabilities))
	require.NotNil(t, row.ConnectedAt)
	require.NotNil(t, row.LastHeartbeatAt)
	assert.Equal(t, 1.0, testutil.ToFloat64(r.metrics.connected))
	assert.Equal(t, 1.0, testutil.ToFloat64(r.metrics.sessions.WithLabelValues("accepted")))
	assert.Equal(t, 1.0, testutil.ToFloat64(r.metrics.messages.WithLabelValues("hello", "received")))
	assert.Equal(t, 1.0, testutil.ToFloat64(r.metrics.messages.WithLabelValues("welcome", "sent")))

	require.NoError(t, a.stream.CloseSend())
	_, err := a.stream.Recv()
	assert.ErrorContains(t, err, "EOF")
	cluster.requireDisconnected(t)
	assert.Equal(t, cluster.id, (<-subscription.Events()).ID)
	assert.Eventually(t, func() bool { return testutil.ToFloat64(r.metrics.connected) == 0 }, 10*time.Second, time.Millisecond)
}

func TestHub_Connect_RefusesBadTokens(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	revoked := newCluster(t, store, "prod-west")
	revoked.revoke(t)
	r := startReplica(t, store, replicaOptions{deaf: true})
	good := cluster.token.Reveal()
	for name, headers := range map[string][]string{
		"none": nil, "empty": {"Bearer "}, "unknown": {"Bearer nnk_unknown"}, "revoked": {"Bearer " + revoked.token.Reveal()},
		"other scheme": {"Basic " + good}, "no scheme": {good}, "two": {"Bearer " + good, "Bearer " + good},
	} {
		t.Run(name, func(t *testing.T) {
			dial(t, r, headers...).requireEnd(t, codes.Unauthenticated, 0)
		})
	}
	assert.Equal(t, 7.0, testutil.ToFloat64(r.metrics.sessions.WithLabelValues("rejected")))
	assert.Nil(t, cluster.row(t).SessionID)
}

func TestHub_ServesTLS(t *testing.T) {
	// Any certificate will do. This server only lends its own.
	donor := httptest.NewTLSServer(nil)
	defer donor.Close()
	directory := t.TempDir()
	certFile, keyFile := filepath.Join(directory, "tls.crt"), filepath.Join(directory, "tls.key")
	key, err := x509.MarshalPKCS8PrivateKey(donor.TLS.Certificates[0].PrivateKey)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: donor.Certificate().Raw}), 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0o600))

	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{tls: config.GRPCTLSConfig{CertFile: certFile, KeyFile: keyFile}})
	roots := x509.NewCertPool()
	roots.AddCert(donor.Certificate())
	encryption := credentials.NewTLS(&tls.Config{RootCAs: roots, ServerName: "example.com", MinVersion: tls.VersionTLS12})
	a := dialWith(t, r, encryption, "Bearer "+cluster.token.Reveal())
	a.introduce(t, cluster.hello())
	assert.NotNil(t, a.receive(t).GetWelcome())
}

func TestNew_ReportsWhatIsWrong(t *testing.T) {
	settings := config.Default()
	settings.GRPC.Address = "127.0.0.1:0"
	settings.GRPC.TLS = config.GRPCTLSConfig{CertFile: "/missing.crt", KeyFile: "/missing.key"}
	dependencies := Dependencies{Metrics: prometheus.NewRegistry(), Logger: zaptest.NewLogger(t)}
	_, err := New(t.Context(), settings, dependencies)
	require.ErrorContains(t, err, "grpc.tls")

	settings.GRPC = config.GRPCConfig{Address: "127.0.0.1:wrong"}
	_, err = New(t.Context(), settings, dependencies)
	assert.ErrorContains(t, err, "gRPC listener")
}

func TestHub_Run_SaysGoodbye(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster, waiting := newCluster(t, store, "prod-east"), newCluster(t, store, "prod-west")
	r := startReplica(t, store, replicaOptions{deaf: true})
	a := cluster.connect(t, r)
	silent := dial(t, r, "Bearer "+waiting.token.Reveal())
	require.Eventually(t, func() bool {
		r.registry.mu.Lock()
		defer r.registry.mu.Unlock()
		return len(r.registry.sessions) == 2
	}, 10*time.Second, 5*time.Millisecond)

	start := time.Now()
	r.stop()
	assert.Less(t, time.Since(start), stopTimeout/2)
	a.requireEnd(t, codes.Unavailable, agentpb.Goodbye_REASON_SHUTTING_DOWN)
	silent.requireEnd(t, codes.Unavailable, agentpb.Goodbye_REASON_SHUTTING_DOWN)
	assert.False(t, cluster.row(t).Connected, "known when Run returns")
	assert.Empty(t, r.registry.sessions)
}

func TestHub_HandleEvent(t *testing.T) {
	r := startReplica(t, dbtest.NewStore(t), replicaOptions{deaf: true})
	one, two := &session{agent: agent{clusterID: "1"}, checks: make(chan struct{}, 1)}, &session{agent: agent{clusterID: "2"}, checks: make(chan struct{}, 1)}
	r.registry.add(one)
	r.registry.add(two)
	payload := func(event events.Event) string {
		document, err := json.Marshal(event)
		require.NoError(t, err)
		return string(document)
	}
	checked := func() (sessions []int) {
		for i, s := range []*session{one, two} {
			select {
			case <-s.checks:
				sessions = append(sessions, i+1)
			default:
			}
		}
		return sessions
	}

	r.HandleEvent(payload(events.Event{Type: events.ClusterUpdated, ID: "1", ClusterID: "1"}))
	r.HandleEvent(payload(events.Event{Type: events.ClusterUpdated, ID: "1", ClusterID: "1"})) // Does not block.
	assert.Equal(t, []int{1}, checked())
	r.HandleEvent(payload(events.Event{Type: events.InstanceUpdated, ID: "3", ClusterID: "1"}))
	r.HandleEvent("nonsense")
	assert.Empty(t, checked())
	r.HandleEvent("")
	assert.Equal(t, []int{1, 2}, checked())
}

func TestHub_LivenessJob(t *testing.T) {
	store := dbtest.NewStore(t)
	dead, alive, away := newCluster(t, store, "dead"), newCluster(t, store, "alive"), newCluster(t, store, "away")
	r := startReplica(t, store, replicaOptions{})
	alive.execute(t, `UPDATE clusters SET connected = name <> 'away', last_heartbeat_at = now() - interval '44 seconds'`)
	dead.execute(t, `UPDATE clusters SET last_heartbeat_at = now() - interval '46 seconds' WHERE name <> 'alive'`)
	subscription := r.broker.Subscribe()
	defer subscription.Close()

	job := r.LivenessJob()
	assert.Equal(t, "cluster-liveness-sweeper", job.Name)
	assert.True(t, job.Singleton)
	require.NoError(t, job.Run(t.Context()))

	assert.False(t, dead.row(t).Connected)
	assert.NotNil(t, dead.row(t).DisconnectedAt)
	assert.True(t, alive.row(t).Connected)
	assert.Nil(t, away.row(t).DisconnectedAt)
	assert.Equal(t, dead.id, (<-subscription.Events()).ID)
}

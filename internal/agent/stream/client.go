package stream

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"

	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

const (
	protocolVersion = 1
	maxMessageBytes = 4 << 20
	connectTimeout  = 20 * time.Second
	// The Portal cuts off whoever sends pings more often than every 15 seconds.
	pingInterval = 30 * time.Second
	pingTimeout  = 10 * time.Second
	// uncertainty is how long before a heartbeat something may have happened that was sent only
	// after it.
	uncertainty = time.Minute
)

var errNoConnection = errors.New("cannot connect to the Portal in time")

// Inventory knows the instances in the cluster.
type Inventory interface {
	// Instances returns the present state of all instances. The caller does not change
	// them. A change must be visible here before it is added to the Outbox.
	Instances() []*agentpb.Instance
}

// Sampler measures the instances.
type Sampler interface {
	// SetInterval is told how often the Portal wants it to, each time that the Agent has
	// connected.
	SetInterval(interval time.Duration)
}

// Commands runs what the Portal asks for.
type Commands interface {
	// Handle takes a command. It may wait until the context ends.
	Handle(ctx context.Context, command *agentpb.Command)
	// Resend queues the results of the commands that finished at t or later once more.
	Resend(ctx context.Context, t time.Time)
}

// Dependencies is what a Client works with.
type Dependencies struct {
	Outbox    *Outbox
	Inventory Inventory
	Sampler   Sampler
	Commands  Commands
	Metrics   prometheus.Registerer
	Logger    *zap.Logger
}

// Client keeps the Agent connected to the Portal.
type Client struct {
	settings    config.PortalConfig
	hello       *agentpb.Hello
	outbox      *Outbox
	inventory   Inventory
	sampler     Sampler
	commands    Commands
	metrics     clientMetrics
	logger      *zap.Logger
	dialOptions []grpc.DialOption // more of them, for tests
	// confirmed is when the Agent sent the last heartbeat that the Portal has answered. It
	// answers in order, so it has everything that was sent before. Only Run uses this.
	confirmed time.Time
}

// NewClient returns a Client that introduces itself with hello, to which it adds the
// version of the protocol and an ID for this process.
func NewClient(settings config.PortalConfig, hello *agentpb.Hello, dependencies Dependencies) *Client {
	hello.ProtocolVersion = protocolVersion
	hello.SessionId = naming.NewID()
	return &Client{
		settings: settings, hello: hello, outbox: dependencies.Outbox, inventory: dependencies.Inventory,
		sampler: dependencies.Sampler, commands: dependencies.Commands, metrics: newClientMetrics(dependencies.Metrics),
		logger: dependencies.Logger.Named("stream").With(logging.SessionID(hello.GetSessionId())),
	}
}

// Run stays connected until the context is over.
func (c *Client) Run(ctx context.Context) {
	if !c.settings.TLS.Enabled {
		c.logger.Warn("the connection to the portal is not encrypted, and neither is the token sent over it")
	}
	var pauses backoff
	for {
		lasted, err := c.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		if goodbye, ok := errors.AsType[*goodbyeError](err); ok && goodbye.reason == agentpb.Goodbye_REASON_SHUTTING_DOWN {
			pauses = backoff{} // Another replica is waiting.
		}
		pause := pauses.next(lasted)
		c.logger.Warn("not connected to the portal", zap.Error(err), zap.Duration("lasted_seconds", lasted), zap.Duration("retry_in_seconds", pause))
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		c.metrics.reconnects.Inc()
	}
}

// connect opens a session and serves it until it ends. It returns for how long the
// Portal has accepted the Agent, and why that is over.
func (c *Client) connect(ctx context.Context) (lasted time.Duration, err error) {
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	connection, stream, err := c.dial(ctx, end)
	if connection != nil {
		defer func() { _ = connection.Close() }() // It is of no use any more.
	}
	if err != nil {
		return 0, explain(ctx, err)
	}
	s := &session{
		stream: stream, outbox: c.outbox, inventory: c.inventory, commands: c.commands, logger: c.logger,
		end: end, resync: make(chan struct{}, 1),
	}
	welcome, err := s.open(c.hello)
	if err != nil {
		return 0, explain(ctx, err)
	}
	c.logger.Info("connected to the portal",
		zap.String("cluster_id", welcome.GetClusterId()), zap.Duration("heartbeat_interval_seconds", welcome.GetHeartbeatInterval().AsDuration()))
	c.sampler.SetInterval(welcome.GetMetricsInterval().AsDuration())
	c.metrics.connected.Set(1)
	defer c.metrics.connected.Set(0)
	started := time.Now()
	err = s.run(ctx, welcome.GetHeartbeatInterval().AsDuration(), c.confirmed.Add(-uncertainty))
	if s.confirmed.After(c.confirmed) { // Otherwise what was uncertain before still is.
		c.confirmed = s.confirmed
	}
	return time.Since(started), err
}

// dial connects to the Portal and opens a stream, which lasts until ctx ends. Files are
// read again every time, because tokens and certificates are replaced.
func (c *Client) dial(ctx context.Context, end context.CancelCauseFunc) (*grpc.ClientConn, portalStream, error) {
	token, err := c.readToken()
	if err != nil {
		return nil, nil, err
	}
	encryption, err := c.transportCredentials()
	if err != nil {
		return nil, nil, err
	}
	options := append([]grpc.DialOption{
		grpc.WithTransportCredentials(encryption),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: pingInterval, Timeout: pingTimeout, PermitWithoutStream: true}),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(maxMessageBytes), grpc.MaxCallSendMsgSize(maxMessageBytes)),
		grpc.WithDisableServiceConfig(),
	}, c.dialOptions...)
	connection, err := grpc.NewClient(c.settings.Address, options...)
	if err != nil {
		return nil, nil, err
	}
	timeout := time.AfterFunc(connectTimeout, func() { end(errNoConnection) })
	defer timeout.Stop()
	stream, err := agentpb.NewAgentHubClient(connection).Connect(
		metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token.Reveal()))
	return connection, stream, err
}

func (c *Client) readToken() (secret.Value, error) {
	content, err := os.ReadFile(c.settings.TokenFile)
	if err != nil {
		return secret.Value{}, fmt.Errorf("read the cluster token: %w", err)
	}
	token := strings.TrimSpace(string(content))
	if token == "" {
		return secret.Value{}, fmt.Errorf("%s contains no cluster token", c.settings.TokenFile)
	}
	return secret.New(token), nil
}

func (c *Client) transportCredentials() (credentials.TransportCredentials, error) {
	settings := c.settings.TLS
	if !settings.Enabled {
		return insecure.NewCredentials(), nil
	}
	encryption := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: settings.ServerName}
	if settings.CAFile != "" {
		bundle, err := os.ReadFile(settings.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read portal.tls.caFile: %w", err)
		}
		encryption.RootCAs = x509.NewCertPool()
		if !encryption.RootCAs.AppendCertsFromPEM(bundle) {
			return nil, fmt.Errorf("%s contains no certificate", settings.CAFile)
		}
	}
	return credentials.NewTLS(encryption), nil
}

// explain returns why ctx was ended, if it was, because err then only says that it was.
func explain(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

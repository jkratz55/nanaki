package hub

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/clientip"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/jobs"
	samples "github.com/jkratz55/nanaki/internal/portal/metrics"
	"github.com/jkratz55/nanaki/internal/portal/operations"
)

const (
	maxMessageBytes = 4 << 20
	// Agents send a ping every 30 seconds. Whoever sends many more is cut off.
	minPingInterval = 15 * time.Second
	pingInterval    = 30 * time.Second
	pingTimeout     = 10 * time.Second

	defaultHelloTimeout   = 10 * time.Second
	defaultRecordInterval = 10 * time.Second
	queryTimeout          = 5 * time.Second
	ingestTimeout         = 30 * time.Second // to store what an Agent reports, which may be a lot
	stopTimeout           = 10 * time.Second
	sweepInterval         = 15 * time.Second
	defaultClaimInterval  = 2 * time.Second
)

// Dependencies is what the Hub works with.
type Dependencies struct {
	Store      *db.Store
	Operations *operations.Tracker
	ReplicaID  string
	Metrics    prometheus.Registerer
	Logger     *zap.Logger
}

// Hub accepts the connections of Agents.
type Hub struct {
	agentpb.UnimplementedAgentHubServer
	store         *db.Store
	operations    *operations.Tracker
	replicaID     string
	settings      config.AgentsConfig
	authenticator *authenticator
	extractIP     echo.IPExtractor
	registry      *registry
	metrics       *metrics
	samples       *samples.Recorder
	logger        *zap.Logger
	server        *grpc.Server
	listener      net.Listener
	stopping      chan struct{} // closed when the sessions have to end

	helloTimeout   time.Duration
	recordInterval time.Duration // the least time between two heartbeats in the database
	claimInterval  time.Duration // the most time between two looks for operations
}

// New opens the listener, so that a port that is taken is noticed at once. Run starts
// serving.
func New(ctx context.Context, settings config.Config, dependencies Dependencies) (*Hub, error) {
	logger := dependencies.Logger.Named("hub")
	options := []grpc.ServerOption{
		grpc.MaxRecvMsgSize(maxMessageBytes), grpc.MaxSendMsgSize(maxMessageBytes),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: minPingInterval, PermitWithoutStream: true}),
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: pingInterval, Timeout: pingTimeout}),
	}
	if files := settings.GRPC.TLS; files.CertFile != "" {
		load := func() (*tls.Certificate, error) {
			certificate, err := tls.LoadX509KeyPair(files.CertFile, files.KeyFile)
			return &certificate, err
		}
		if _, err := load(); err != nil {
			return nil, fmt.Errorf("grpc.tls: %w", err)
		}
		options = append(options, grpc.Creds(credentials.NewTLS(&tls.Config{
			MinVersion: tls.VersionTLS12,
			// Agents connect rarely, and the certificate is renewed while the Portal runs.
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return load() },
		})))
	}
	extractIP, err := clientip.NewExtractor(settings.HTTP.TrustedProxyCIDRs)
	if err != nil {
		return nil, err
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", settings.GRPC.Address)
	if err != nil {
		return nil, fmt.Errorf("gRPC listener: %w", err)
	}
	h := &Hub{
		store: dependencies.Store, operations: dependencies.Operations, replicaID: dependencies.ReplicaID, settings: settings.Agents,
		authenticator: &authenticator{store: dependencies.Store, logger: logger},
		extractIP:     extractIP,
		registry:      newRegistry(), metrics: newMetrics(dependencies.Metrics), logger: logger,
		samples: samples.NewRecorder(dependencies.Store, settings.Retention.Metrics, clock.System{}, dependencies.Metrics, logger),
		server:  grpc.NewServer(options...), listener: listener, stopping: make(chan struct{}),
		helloTimeout: defaultHelloTimeout, recordInterval: defaultRecordInterval, claimInterval: defaultClaimInterval,
	}
	agentpb.RegisterAgentHubServer(h.server, h)
	return h, nil
}

// Address returns the address that the Hub listens on.
func (h *Hub) Address() string {
	return h.listener.Addr().String()
}

// Run serves until the context is over. Then it says goodbye to the Agents, which
// connect to another replica.
func (h *Hub) Run(ctx context.Context) error {
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		close(h.stopping)
		cutOff := time.AfterFunc(stopTimeout, h.server.Stop)
		defer cutOff.Stop()
		h.server.GracefulStop()
	})
	defer stop()
	h.logger.Info("waiting for agents", zap.String("address", h.Address()))
	if err := h.server.Serve(h.listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		h.server.Stop() // Whoever is still connected is better off with another replica.
		return fmt.Errorf("gRPC listener: %w", err)
	}
	<-stopped // Serve returns as soon as the stopping starts.
	return nil
}

// Connect serves one Agent.
func (h *Hub) Connect(stream agentStream) (err error) {
	defer func() {
		// A mistake in here must not end the Portal.
		if cause := recover(); cause != nil {
			h.logger.Error("session panicked", zap.Any("cause", cause), zap.Stack("stack"))
			err = status.Error(codes.Internal, "internal error")
		}
	}()
	agent, err := h.authenticator.identify(stream.Context())
	if err != nil {
		h.metrics.countSession(outcomeRejected)
		h.logger.Info("agent refused", zap.Error(err))
		return err
	}
	agent.address = clientAddress(stream.Context(), h.extractIP)
	s := newSession(h, stream, agent)
	h.registry.add(s)
	defer h.registry.remove(s)
	return s.run(stream.Context())
}

// HandleEvent is for messages on events.ChannelEvents. A cluster's connection or tokens
// may have changed on another replica.
func (h *Hub) HandleEvent(payload string) {
	if payload == "" { // Something may have been missed.
		h.registry.recheck("")
		return
	}
	var event events.Event
	if err := json.Unmarshal([]byte(payload), &event); err == nil && event.Type == events.ClusterUpdated {
		h.registry.recheck(event.ClusterID)
	}
}

// HandleOperations is for messages on events.ChannelOps, which name a cluster for which there
// are operations.
func (h *Hub) HandleOperations(clusterID string) {
	h.registry.requestClaim(clusterID)
}

// LivenessJob disconnects clusters whose replica has died without doing so itself.
func (h *Hub) LivenessJob() jobs.Job {
	return jobs.Job{Name: "cluster-liveness-sweeper", Every: sweepInterval, Singleton: true, Run: h.disconnectSilent}
}

func (h *Hub) disconnectSilent(ctx context.Context) error {
	return h.store.WithTx(ctx, func(tx *db.Tx) error {
		silent, err := tx.DisconnectSilentClusters(ctx, h.settings.DisconnectAfter.Seconds())
		if err != nil {
			return err
		}
		for _, cluster := range silent {
			h.logger.Warn("cluster given up: no heartbeat", logging.Cluster(cluster.Name))
			if err := publishCluster(ctx, tx, cluster.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

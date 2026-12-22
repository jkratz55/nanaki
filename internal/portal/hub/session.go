package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// agentStream is the Portal's end of a stream.
type agentStream = grpc.BidiStreamingServer[agentpb.AgentMessage, agentpb.PortalMessage]

// arrival is what has come out of a stream: a message or the end of it.
type arrival struct {
	message *agentpb.AgentMessage
	err     error
}

// session is the connection of one Agent. One goroutine does everything but receiving,
// so nothing in here needs a lock.
type session struct {
	hub    *Hub
	stream agentStream
	agent  agent
	// connectionID tells this connection from others of the same cluster, and also from
	// others of the same Agent.
	connectionID string
	arrivals     chan arrival
	checks       chan struct{} // holds one request; more would not change anything
	lastSequence uint64
	lastRecorded time.Time // when the database last heard of a heartbeat
	ingester     *ingester
	logger       *zap.Logger
}

func newSession(hub *Hub, stream agentStream, agent agent) *session {
	s := &session{
		hub: hub, stream: stream, agent: agent, connectionID: naming.NewID(),
		arrivals: make(chan arrival), checks: make(chan struct{}, 1),
	}
	s.logger = hub.logger.With(logging.Cluster(agent.clusterName), zap.String("connection_id", s.connectionID))
	s.ingester = &ingester{
		store: hub.store, agent: agent, connectionID: s.connectionID, recorder: instances.NewRecorder(agent.clusterID, s.logger),
		requestSnapshot: s.requestSnapshot, logger: s.logger,
	}
	// The token may have been revoked before the registry knew this session.
	s.requestCheck()
	return s
}

// requestCheck makes the session find out whether it may go on. It never waits.
func (s *session) requestCheck() {
	select {
	case s.checks <- struct{}{}:
	default: // Already requested.
	}
}

// run serves the Agent until one side ends the connection. It returns the status for
// the Agent.
func (s *session) run(ctx context.Context) error {
	go s.receive(ctx)
	hello, err := s.awaitHello(ctx)
	if err == nil {
		err = s.open(ctx, hello)
	}
	if err != nil {
		s.hub.metrics.countSession(outcomeRejected)
		s.logger.Warn("agent refused", zap.Error(err))
		return s.end(err)
	}
	started := time.Now()
	s.hub.metrics.countSession(outcomeAccepted)
	s.hub.metrics.connected.Inc()
	defer s.hub.metrics.connected.Dec()
	defer s.close(ctx)
	s.logger = s.logger.With(logging.SessionID(hello.GetSessionId()))
	s.logger.Info("agent connected",
		zap.String("agent_version", hello.GetAgentVersion()), zap.String("kubernetes_version", hello.GetKubernetesVersion()))

	err = s.serve(ctx)
	if errors.Is(err, endSuperseded) {
		s.hub.metrics.countSession(outcomeSuperseded)
	}
	s.logger.Info("agent disconnected", zap.NamedError("reason", err), zap.Duration("duration", time.Since(started)))
	return s.end(err)
}

// receive passes on what the Agent sends until the stream ends, which it does at the
// latest when run returns.
func (s *session) receive(ctx context.Context) {
	for {
		message, err := s.stream.Recv()
		select {
		case s.arrivals <- arrival{message, err}:
		case <-ctx.Done():
			return
		}
		if err != nil {
			return
		}
	}
}

func (s *session) awaitHello(ctx context.Context) (*agentpb.Hello, error) {
	timeout := time.NewTimer(s.hub.helloTimeout)
	defer timeout.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.hub.stopping:
		return nil, endShuttingDown
	case <-timeout.C:
		return nil, endSilent
	case first := <-s.arrivals:
		if first.err != nil {
			return nil, first.err
		}
		s.observe(first.message)
		hello := first.message.GetHello()
		if hello == nil {
			return nil, endNoHello
		}
		return hello, checkHello(hello, s.agent.clusterName)
	}
}

// open makes this the cluster's current connection. The event makes older ones, on
// any replica, notice that they no longer are.
func (s *session) open(ctx context.Context, hello *agentpb.Hello) error {
	capabilities := hello.GetCapabilities()
	if capabilities == nil {
		capabilities = &agentpb.AgentCapabilities{}
	}
	document, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(capabilities)
	if err != nil {
		return fmt.Errorf("encode capabilities: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	s.lastRecorded = time.Now()
	return s.hub.store.WithTx(ctx, func(tx *db.Tx) error {
		err := tx.ConnectCluster(ctx, dbgen.ConnectClusterParams{
			ID: s.agent.clusterID, ConnectionID: s.connectionID, SessionID: hello.GetSessionId(), Replica: s.hub.replicaID,
			AgentVersion: hello.GetAgentVersion(), KubernetesVersion: hello.GetKubernetesVersion(), Capabilities: document,
		})
		if err != nil {
			return err
		}
		return publishCluster(ctx, tx, s.agent.clusterID)
	})
}

// serve welcomes the Agent and then answers its messages.
func (s *session) serve(ctx context.Context) error {
	err := s.send(&agentpb.PortalMessage{Body: &agentpb.PortalMessage_Welcome{Welcome: &agentpb.Welcome{
		ClusterId:         s.agent.clusterID,
		HeartbeatInterval: durationpb.New(s.hub.settings.HeartbeatInterval),
		MetricsInterval:   durationpb.New(s.hub.settings.MetricsInterval),
		ServerTime:        timestamppb.Now(),
	}}})
	if err != nil {
		return err
	}
	silence := time.NewTimer(s.hub.settings.DisconnectAfter)
	defer silence.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.hub.stopping:
			return endShuttingDown
		case <-silence.C:
			return endSilent
		case <-s.checks:
			err = s.check(ctx)
		case next := <-s.arrivals:
			if next.err != nil {
				return next.err
			}
			silence.Reset(s.hub.settings.DisconnectAfter)
			s.observe(next.message)
			err = s.handle(ctx, next.message)
		}
		if err != nil {
			return err
		}
	}
}

// observe counts a message and notices missing ones, which would be a mistake in the
// Agent: a stream loses nothing.
func (s *session) observe(message *agentpb.AgentMessage) {
	s.hub.metrics.countMessage(message, received)
	if want := s.lastSequence + 1; message.GetSeq() != want {
		s.logger.Warn("messages missing", zap.Uint64("expected", want), zap.Uint64("received", message.GetSeq()))
	}
	s.lastSequence = message.GetSeq()
}

func (s *session) handle(ctx context.Context, message *agentpb.AgentMessage) error {
	switch body := message.GetBody().(type) {
	case *agentpb.AgentMessage_Hello:
		return endNoHello
	case *agentpb.AgentMessage_Heartbeat:
		err := s.send(&agentpb.PortalMessage{Body: &agentpb.PortalMessage_HeartbeatAck{
			HeartbeatAck: &agentpb.HeartbeatAck{SentAt: body.Heartbeat.GetSentAt()},
		}})
		if err != nil || time.Since(s.lastRecorded) < s.hub.recordInterval {
			return err
		}
		s.lastRecorded = time.Now()
		return s.check(ctx)
	case *agentpb.AgentMessage_SnapshotBegin:
		s.ingester.begin(body.SnapshotBegin)
		return nil
	case *agentpb.AgentMessage_InstanceUpdate:
		return s.ingester.update(ctx, body.InstanceUpdate)
	case *agentpb.AgentMessage_InstanceRemoved:
		return s.ingester.remove(ctx, body.InstanceRemoved)
	case *agentpb.AgentMessage_SnapshotEnd:
		return s.ingester.end(ctx, body.SnapshotEnd)
	case *agentpb.AgentMessage_MetricsBatch:
		s.recordSamples(ctx, body.MetricsBatch)
		return nil
	default:
		// Commands come with WP-50. Also what a newer Agent sends is ignored.
		s.logger.Debug("message ignored", zap.String("type", typeOf(message)))
		return nil
	}
}

// recordSamples stores measurements. If that fails they are lost, but this is no reason to
// end the session: the Agent does not send them again.
func (s *session) recordSamples(ctx context.Context, batch *agentpb.MetricsBatch) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	if err := s.hub.samples.Record(ctx, s.agent.clusterID, batch.GetSamples()); err != nil {
		s.logger.Warn("cannot store samples; they are lost", zap.Int("samples", len(batch.GetSamples())), zap.Error(err))
	}
}

// check returns an ending if the session may not go on. Otherwise it records that the
// Agent is alive. The database being down is no reason to end a session.
func (s *session) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	err := s.hub.store.WithTx(ctx, func(tx *db.Tx) error {
		connected, err := tx.IsClusterConnected(ctx, dbgen.IsClusterConnectedParams{ID: s.agent.clusterID, TokenID: s.agent.tokenID})
		if errors.Is(err, pgx.ErrNoRows) {
			return endRevoked
		}
		if err != nil {
			return err
		}
		recorded, err := tx.RecordHeartbeat(ctx, dbgen.RecordHeartbeatParams{ID: s.agent.clusterID, ConnectionID: s.connectionID})
		if err != nil {
			return err
		}
		if recorded == 0 {
			return endSuperseded
		}
		if err := tx.TouchClusterToken(ctx, s.agent.tokenID); err != nil {
			return err
		}
		if connected {
			return nil
		}
		// The sweeper has given up on this session, for instance because the database
		// was down for a while.
		return publishCluster(ctx, tx, s.agent.clusterID)
	})
	var end *ending
	if err == nil || errors.As(err, &end) {
		return err
	}
	s.logger.Warn("cannot record that the agent is alive", zap.Error(err))
	return nil
}

// close says that the cluster is disconnected, unless there is a newer connection.
func (s *session) close(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queryTimeout)
	defer cancel()
	err := s.hub.store.WithTx(ctx, func(tx *db.Tx) error {
		changed, err := tx.DisconnectCluster(ctx, dbgen.DisconnectClusterParams{ID: s.agent.clusterID, ConnectionID: s.connectionID})
		if err != nil || changed == 0 {
			return err
		}
		return publishCluster(ctx, tx, s.agent.clusterID)
	})
	if err != nil {
		s.logger.Warn("cannot record that the agent has disconnected; the sweeper will", zap.Error(err))
	}
}

// end says goodbye if there is a reason to, and returns the status for the Agent.
func (s *session) end(err error) error {
	var end *ending
	switch {
	case err == nil || errors.Is(err, io.EOF): // The Agent is done.
		return nil
	case errors.As(err, &end):
		if end.goodbye != agentpb.Goodbye_REASON_UNSPECIFIED {
			// If this fails, the Agent has gone away already.
			_ = s.send(&agentpb.PortalMessage{Body: &agentpb.PortalMessage_Goodbye{
				Goodbye: &agentpb.Goodbye{Reason: end.goodbye, Message: end.message},
			}})
		}
		return status.Error(end.code, end.message)
	case status.Code(err) != codes.Unknown: // from the stream
		return err
	case errors.Is(err, context.Canceled):
		return status.FromContextError(err).Err()
	default:
		return errTryAgain
	}
}

func (s *session) requestSnapshot(reason string) error {
	return s.send(&agentpb.PortalMessage{Body: &agentpb.PortalMessage_ResyncRequest{ResyncRequest: &agentpb.ResyncRequest{Reason: reason}}})
}

func (s *session) send(message *agentpb.PortalMessage) error {
	if err := s.stream.Send(message); err != nil {
		return err
	}
	s.hub.metrics.countMessage(message, sent)
	return nil
}

func publishCluster(ctx context.Context, tx *db.Tx, id string) error {
	return events.Publish(ctx, tx, events.Event{Type: events.ClusterUpdated, ID: id, ClusterID: id})
}

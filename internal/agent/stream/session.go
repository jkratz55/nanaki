package stream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	welcomeTimeout = 10 * time.Second
	// silentIntervals is after how many heartbeats without any answer the connection is
	// considered dead.
	silentIntervals = 3
)

var (
	errNoWelcome = errors.New("the Portal did not answer in time")
	errSilent    = errors.New("the Portal has stopped answering")
)

// goodbyeError is the Portal's announcement that it ends the session.
type goodbyeError struct {
	reason  agentpb.Goodbye_Reason
	message string
}

// Error returns the Portal's explanation.
func (e *goodbyeError) Error() string {
	return fmt.Sprintf("the Portal said goodbye (%s): %s", e.reason, e.message)
}

// portalStream is the Agent's end of a stream.
type portalStream = grpc.BidiStreamingClient[agentpb.AgentMessage, agentpb.PortalMessage]

// session is one stream. One goroutine sends, which is why nothing about sending needs
// a lock, and another receives.
type session struct {
	stream    portalStream
	outbox    *Outbox
	inventory Inventory
	commands  Commands
	logger    *zap.Logger
	end       context.CancelCauseFunc // ends the stream, and with it both goroutines
	resync    chan struct{}           // holds one request for a snapshot
	sequence  uint64
	confirmed time.Time // of the last heartbeat that the Portal has answered; the receiver sets it
}

// open introduces the Agent and returns the Portal's welcome.
func (s *session) open(hello *agentpb.Hello) (*agentpb.Welcome, error) {
	timeout := time.AfterFunc(welcomeTimeout, func() { s.end(errNoWelcome) })
	defer timeout.Stop()
	err := s.send(&agentpb.AgentMessage{Body: &agentpb.AgentMessage_Hello{Hello: hello}})
	if err != nil && !errors.Is(err, io.EOF) { // io.EOF means that Recv knows more.
		return nil, err
	}
	first, err := s.stream.Recv()
	if err != nil {
		return nil, err
	}
	if goodbye := first.GetGoodbye(); goodbye != nil {
		return nil, &goodbyeError{goodbye.GetReason(), goodbye.GetMessage()}
	}
	welcome := first.GetWelcome()
	if welcome.GetHeartbeatInterval().AsDuration() <= 0 {
		return nil, errors.New("the Portal did not say Welcome and how often it wants a heartbeat")
	}
	return welcome, nil
}

// run serves an open session until the context ends, which is also what happens to it
// when the stream breaks. It returns why. What has happened to commands after uncertain, the
// Portal may not know.
func (s *session) run(ctx context.Context, heartbeatInterval time.Duration, uncertain time.Time) error {
	limit := silentIntervals * heartbeatInterval
	silence := time.AfterFunc(limit, func() { s.end(errSilent) })
	defer silence.Stop()
	received := make(chan struct{})
	go func() {
		defer close(received)
		s.commands.Resend(ctx, uncertain)
		s.end(s.receive(ctx, func() { silence.Reset(limit) }))
	}()
	if err := s.write(ctx, heartbeatInterval); err != nil {
		s.logger.Debug("writing ended", zap.Error(err))
	}
	// Whatever has ended the writing has ended the stream too. The receiver learns why.
	<-received
	return context.Cause(ctx)
}

// receive handles what the Portal sends, until the stream ends. It calls alive for every
// message. It never returns nil.
func (s *session) receive(ctx context.Context, alive func()) error {
	for {
		message, err := s.stream.Recv()
		if err != nil {
			return fmt.Errorf("receive: %w", err)
		}
		alive()
		switch body := message.GetBody().(type) {
		case *agentpb.PortalMessage_HeartbeatAck:
			s.confirmed = body.HeartbeatAck.GetSentAt().AsTime()
		case *agentpb.PortalMessage_Goodbye:
			return &goodbyeError{body.Goodbye.GetReason(), body.Goodbye.GetMessage()}
		case *agentpb.PortalMessage_ResyncRequest:
			s.logger.Info("the portal wants a new snapshot", zap.String("reason", body.ResyncRequest.GetReason()))
			select {
			case s.resync <- struct{}{}:
			default: // The snapshot that is about to be sent will do.
			}
		case *agentpb.PortalMessage_Command:
			s.commands.Handle(ctx, body.Command)
		default: // from a newer Portal
			s.logger.Warn("message ignored", zap.String("type", fmt.Sprintf("%T", body)))
		}
	}
}

// write sends a snapshot and then whatever there is to send, until the stream ends.
func (s *session) write(ctx context.Context, heartbeatInterval time.Duration) error {
	heartbeat := time.NewTicker(heartbeatInterval)
	defer heartbeat.Stop()
	if err := s.sendSnapshot(heartbeat.C); err != nil {
		return err
	}
	always := make(chan struct{})
	close(always)
	for {
		message := s.outbox.next()
		something := (<-chan struct{})(s.outbox.wake)
		if message != nil {
			something = always
		}
		var err error
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-heartbeat.C:
			err = s.sendHeartbeat()
		case <-s.resync:
			err = s.sendSnapshot(heartbeat.C)
		case <-something:
			if message == nil {
				continue
			}
			if err = s.send(message); err == nil {
				s.outbox.remove(message)
			}
		}
		if err != nil {
			return err
		}
	}
}

// sendSnapshot tells the Portal all there is. Nothing but heartbeats may come between
// its messages: what the Portal does not find in the snapshot, it takes for removed
// (SPEC §12.2). Whatever changes meanwhile waits in the Outbox.
func (s *session) sendSnapshot(heartbeat <-chan time.Time) error {
	// In this order: a change in between is then sent twice rather than not at all.
	s.outbox.discardState()
	instances := s.inventory.Instances()
	id := naming.NewID()
	err := s.send(&agentpb.AgentMessage{Body: &agentpb.AgentMessage_SnapshotBegin{SnapshotBegin: &agentpb.SnapshotBegin{SnapshotId: id}}})
	if err != nil {
		return err
	}
	for _, instance := range instances {
		select {
		case <-heartbeat:
			if err := s.sendHeartbeat(); err != nil {
				return err
			}
		default:
		}
		update := &agentpb.InstanceUpdate{Instance: instance, SnapshotId: id}
		if err := s.send(&agentpb.AgentMessage{Body: &agentpb.AgentMessage_InstanceUpdate{InstanceUpdate: update}}); err != nil {
			return err
		}
	}
	return s.send(&agentpb.AgentMessage{Body: &agentpb.AgentMessage_SnapshotEnd{
		SnapshotEnd: &agentpb.SnapshotEnd{SnapshotId: id, InstanceCount: count(instances)},
	}})
}

func (s *session) sendHeartbeat() error {
	return s.send(&agentpb.AgentMessage{Body: &agentpb.AgentMessage_Heartbeat{
		Heartbeat: &agentpb.Heartbeat{SentAt: timestamppb.Now(), Instances: count(s.inventory.Instances())},
	}})
}

// send numbers a message and sends it. An error means that the stream has ended; it is
// io.EOF if the reason has to come from Recv.
func (s *session) send(message *agentpb.AgentMessage) error {
	s.sequence++
	message.Seq = s.sequence
	valid, problem := sendable(message)
	if problem != nil {
		logger := s.logger
		if ref := message.GetInstanceUpdate().GetInstance().GetRef(); ref != nil {
			logger = logger.With(logging.Instance(ref.GetNamespace(), ref.GetName()))
		}
		logger.Warn("replaced text that is not UTF-8 in a message", zap.String("type", fmt.Sprintf("%T", message.GetBody())), zap.Error(problem))
	}
	return s.stream.Send(valid)
}

func count(instances []*agentpb.Instance) uint32 {
	return uint32(len(instances)) //nolint:gosec // A cluster has fewer than 4 billion.
}

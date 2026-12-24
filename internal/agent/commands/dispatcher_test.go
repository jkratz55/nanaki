package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
)

// fakeOutbox writes down what is sent.
type fakeOutbox struct {
	mu       sync.Mutex
	messages []*agentpb.AgentMessage
}

func (o *fakeOutbox) AddControl(ctx context.Context, message *agentpb.AgentMessage) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.messages = append(o.messages, message)
	return nil
}

// take describes the messages since the last call.
func (o *fakeOutbox) take() (descriptions []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, message := range o.messages {
		switch body := message.GetBody().(type) {
		case *agentpb.AgentMessage_CommandAck:
			descriptions = append(descriptions, "ack "+body.CommandAck.GetCommandId())
		case *agentpb.AgentMessage_CommandProgress:
			descriptions = append(descriptions, "progress "+body.CommandProgress.GetCommandId()+": "+body.CommandProgress.GetMessage())
		case *agentpb.AgentMessage_CommandResult:
			result := body.CommandResult
			descriptions = append(descriptions, fmt.Sprintf("result %s: %s %s", result.GetCommandId(), result.GetStatus(), result.GetErrorCode()))
		}
	}
	o.messages = nil
	return descriptions
}

type fakeInventory struct{ instances []*agentpb.Instance }

func (i *fakeInventory) Instances() []*agentpb.Instance { return i.instances }

// fakeExecutor waits until the test finishes a command.
type fakeExecutor struct {
	started []string // command IDs
	finish  map[string]chan error
}

func (e *fakeExecutor) execute(ctx context.Context, work work) (output, error) {
	id := work.command.GetId()
	e.started = append(e.started, id)
	work.report("begun")
	select {
	case err := <-e.finish[id]:
		if err != nil && err.Error() == "panic" {
			panic("oops")
		}
		return output{content: map[string]any{"id": id}, sealed: []byte("sealed")}, err
	case <-ctx.Done():
		return output{}, newFailure(agentpb.CommandResult_ERROR_CODE_UNSPECIFIED, "only half done")
	}
}

// testDispatcher is a running Dispatcher. It must be made in a synctest bubble.
type testDispatcher struct {
	*Dispatcher
	outbox   *fakeOutbox
	executor *fakeExecutor // of all commands
	stop     context.CancelFunc
}

func newTestDispatcher(t *testing.T, instances ...string) *testDispatcher {
	t.Helper()
	return newConcurrentDispatcher(t, 1, instances...)
}

func newConcurrentDispatcher(t *testing.T, concurrency int, instances ...string) *testDispatcher {
	t.Helper()
	inventory := &fakeInventory{}
	for _, name := range instances {
		inventory.instances = append(inventory.instances, &agentpb.Instance{Ref: newRef(name)})
	}
	d := &testDispatcher{outbox: &fakeOutbox{}, executor: &fakeExecutor{finish: map[string]chan error{}}}
	d.Dispatcher = New(config.CommandsConfig{Concurrency: concurrency, ResultCacheSize: 10, ResultCacheMaxBytes: 1000}, Dependencies{
		Inventory: inventory, Outbox: d.outbox, Metrics: prometheus.NewRegistry(), Logger: zap.NewNop(),
	})
	d.restarter, d.flusher, d.diagnoser, d.revealer, d.rotator = d.executor, d.executor, d.executor, d.executor, d.executor
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		d.Run(ctx)
	}()
	d.stop = func() {
		stop()
		<-stopped
	}
	t.Cleanup(d.stop)
	return d
}

func newRef(name string) *agentpb.InstanceRef {
	return &agentpb.InstanceRef{Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, Namespace: "redis", Name: name, Uid: name + "-uid"}
}

// newCommand returns a command with a minute's time.
func newCommand(id, instance string, change func(*agentpb.Command)) *agentpb.Command {
	command := &agentpb.Command{Id: id, Target: newRef(instance), Deadline: timestamppb.New(time.Now().Add(time.Minute))}
	change(command)
	return command
}

func isRestart(command *agentpb.Command) { command.Action = &agentpb.Command_Restart{} }

func isFlush(command *agentpb.Command) {
	command.Action = &agentpb.Command_Flush{Flush: &agentpb.FlushCommand{}}
}

func isDiagnostic(command *agentpb.Command) { command.Action = &agentpb.Command_Diagnostic{} }

func isReveal(command *agentpb.Command) { command.Action = &agentpb.Command_Reveal{} }
func isRotate(command *agentpb.Command) { command.Action = &agentpb.Command_Rotate{} }

// send hands a command to the Dispatcher and waits until nothing happens any more.
func (d *testDispatcher) send(command *agentpb.Command) {
	d.executor.finish[command.GetId()] = make(chan error, 1)
	d.Handle(context.Background(), command)
	synctest.Wait()
}

func (d *testDispatcher) finish(id string, err error) {
	d.executor.finish[id] <- err
	synctest.Wait()
}

func TestDispatcher_Run_ReportsHowACommandGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTestDispatcher(t, "orders")
		d.send(newCommand("1", "orders", isRestart))
		assert.Equal(t, []string{"ack 1", "progress 1: begun"}, d.outbox.take())
		time.Sleep(3 * time.Second)
		d.finish("1", nil)

		result := d.outbox.messages[0].GetCommandResult()
		assert.Equal(t, agentpb.CommandResult_STATUS_SUCCEEDED, result.GetStatus())
		assert.Equal(t, map[string]any{"id": "1"}, result.GetResult().AsMap())
		assert.Equal(t, "sealed", string(result.GetSealed()))
		assert.Equal(t, 3*time.Second, result.GetFinishedAt().AsTime().Sub(result.GetStartedAt().AsTime()))
		assert.Equal(t, 1.0, testutil.ToFloat64(d.metrics.finished.WithLabelValues("restart", "succeeded")))
	})
}

func TestDispatcher_Run_ExplainsFailures(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"failure", newFailure(agentpb.CommandResult_ERROR_CODE_NO_MASTER, "no master"), "result 1: STATUS_FAILED ERROR_CODE_NO_MASTER"},
		{"rejection", newRejection(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, "no"), "result 1: STATUS_REJECTED ERROR_CODE_UNSUPPORTED"},
		{"unexpected", errors.New("secret detail"), "result 1: STATUS_FAILED ERROR_CODE_INTERNAL"},
		{"panic", errors.New("panic"), "result 1: STATUS_FAILED ERROR_CODE_INTERNAL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newTestDispatcher(t, "orders")
				d.send(newCommand("1", "orders", isFlush))
				d.outbox.take()
				d.finish("1", tt.err)
				assert.NotContains(t, d.outbox.messages[0].GetCommandResult().GetErrorMessage(), "secret")
				assert.Equal(t, []string{tt.want}, d.outbox.take())

				// Neither the instance nor the worker is occupied any more.
				d.send(newCommand("2", "orders", isFlush))
				assert.Equal(t, []string{"ack 2", "progress 2: begun"}, d.outbox.take())
			})
		})
	}
}

// The Portal sends a command again if it is not sure that it has arrived.
func TestNewResult_KeepsWhatIsTooLargeFromEndingTheConnection(t *testing.T) {
	result := newResult(output{content: map[string]any{"name": strings.Repeat("x", maxResultBytes)}}, nil, false)
	assert.Equal(t, agentpb.CommandResult_STATUS_FAILED, result.GetStatus())
	assert.Contains(t, result.GetErrorMessage(), "too large")
	assert.Nil(t, result.GetResult())
}

func TestDispatcher_Handle_RunsNoCommandTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTestDispatcher(t, "orders")
		command := newCommand("1", "orders", isRestart)
		d.send(command)
		d.outbox.take()
		d.Handle(t.Context(), command)
		synctest.Wait()
		assert.Equal(t, []string{"ack 1"}, d.outbox.take(), "it is running")

		d.finish("1", nil)
		assert.Equal(t, []string{"result 1: STATUS_SUCCEEDED ERROR_CODE_UNSPECIFIED"}, d.outbox.take())
		d.Handle(t.Context(), command)
		synctest.Wait()
		assert.Equal(t, []string{"result 1: STATUS_SUCCEEDED ERROR_CODE_UNSPECIFIED"}, d.outbox.take())
		assert.Equal(t, []string{"1"}, d.executor.started)

		d.Handle(t.Context(), &agentpb.Command{})
		synctest.Wait()
		assert.Empty(t, d.outbox.take(), "nobody could make sense of an answer")
	})
}

func TestDispatcher_Handle_ChangesAnInstanceInOneWayAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTestDispatcher(t, "orders", "sessions")
		d.send(newCommand("1", "orders", isRestart))
		d.send(newCommand("2", "orders", isFlush))
		d.send(newCommand("3", "sessions", isRestart))
		assert.Equal(t, []string{
			"ack 1", "progress 1: begun", "ack 2", "result 2: STATUS_REJECTED ERROR_CODE_BUSY", "ack 3", "progress 3: begun",
		}, d.outbox.take())
		d.finish("1", nil)
		d.send(newCommand("4", "orders", isFlush))
		assert.Equal(t, []string{"1", "3", "4"}, d.executor.started)
		d.finish("4", nil)
		d.send(newCommand("5", "orders", isRotate))
		d.send(newCommand("6", "orders", isRestart))
		d.send(newCommand("7", "orders", isReveal))
		assert.Equal(t, []string{"1", "3", "4", "5", "7"}, d.executor.started, "to look at the password changes nothing")
	})
}

func TestDispatcher_Handle_RejectsWhatIsNotPossible(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTestDispatcher(t, "orders")
		d.send(newCommand("name", "payments", isRestart))
		d.send(newCommand("uid", "orders", func(c *agentpb.Command) { isRestart(c); c.Target.Uid = "earlier" }))
		d.send(newCommand("kind", "orders", func(c *agentpb.Command) {
			isRestart(c)
			c.Target.Kind = agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY
		}))
		d.send(newCommand("type", "orders", func(*agentpb.Command) {}))
		assert.Equal(t, []string{
			"ack name", "result name: STATUS_REJECTED ERROR_CODE_NOT_FOUND",
			"ack uid", "result uid: STATUS_REJECTED ERROR_CODE_NOT_FOUND",
			"ack kind", "result kind: STATUS_REJECTED ERROR_CODE_NOT_FOUND",
			"ack type", "result type: STATUS_REJECTED ERROR_CODE_UNSUPPORTED",
		}, d.outbox.take())
		assert.Empty(t, d.executor.started)
	})
}

func TestDispatcher_Run_GivesUpAtTheDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTestDispatcher(t, "orders")
		d.send(newCommand("1", "orders", isRestart))
		d.outbox.take()
		time.Sleep(59 * time.Second)
		synctest.Wait()
		assert.Empty(t, d.outbox.take())
		time.Sleep(time.Second)
		synctest.Wait()
		assert.Equal(t, "only half done", d.outbox.messages[0].GetCommandResult().GetErrorMessage())
		assert.Equal(t, []string{"result 1: STATUS_TIMED_OUT ERROR_CODE_UNSPECIFIED"}, d.outbox.take())
	})
}

// There is one worker. What has waited for it too long must not begin: the user has been told
// that it did not happen.
func TestDispatcher_Run_LetsCommandsWaitForAWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTestDispatcher(t, "a", "b", "c", "d")
		d.send(newCommand("restart", "a", isRestart))
		d.send(newCommand("1", "b", isFlush))
		assert.Equal(t, []string{"restart", "1"}, d.executor.started, "a restart occupies no worker")
		d.send(newCommand("rotate", "c", isRotate))
		assert.Equal(t, []string{"restart", "1", "rotate"}, d.executor.started, "nor does a rotation")
		d.finish("rotate", nil)
		time.Sleep(time.Second)
		d.send(newCommand("2", "c", isFlush))
		d.send(newCommand("late", "d", func(c *agentpb.Command) { isFlush(c); c.Deadline = timestamppb.New(time.Now().Add(time.Second)) }))
		d.outbox.take()
		time.Sleep(time.Second)
		synctest.Wait()
		assert.Equal(t, []string{"result late: STATUS_TIMED_OUT ERROR_CODE_UNSPECIFIED"}, d.outbox.take())
		d.finish("1", nil)
		assert.Equal(t, []string{"restart", "1", "rotate", "2"}, d.executor.started)
	})
}

func TestDispatcher_Run_KeepsAWorkerFreeOfDiagnostics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newConcurrentDispatcher(t, 3, "a", "b")
		for _, id := range []string{"1", "2", "3"} {
			d.send(newCommand(id, "a", isDiagnostic))
		}
		assert.Len(t, d.executor.started, 2)
		d.send(newCommand("reveal", "b", isReveal))
		assert.Equal(t, "reveal", d.executor.started[2], "it does not wait for the diagnostics")
		d.finish(d.executor.started[0], nil)
		assert.Len(t, d.executor.started, 4)
	})
}

func TestDispatcher_Run_AbandonsCommandsAtTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTestDispatcher(t, "orders")
		d.send(newCommand("1", "orders", isRestart))
		d.outbox.take()
		d.stop()
		assert.Empty(t, d.outbox.take(), "a restart that goes on in the cluster has not failed")
		assert.Nil(t, d.results.get("1"))
	})
}

func TestDispatcher_Resend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTestDispatcher(t, "orders")
		for _, id := range []string{"1", "2", "3"} {
			d.send(newCommand(id, "orders", isFlush))
			d.finish(id, nil)
			time.Sleep(time.Minute)
		}
		d.outbox.take()
		d.Resend(t.Context(), time.Now().Add(-2*time.Minute))
		require.Equal(t, []string{
			"result 2: STATUS_SUCCEEDED ERROR_CODE_UNSPECIFIED", "result 3: STATUS_SUCCEEDED ERROR_CODE_UNSPECIFIED",
		}, d.outbox.take())
	})
}

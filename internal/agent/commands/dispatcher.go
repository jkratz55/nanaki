package commands

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/secret"
)

// maxResultBytes keeps results well below the size of a message that would end the connection
// to the Portal. Some of what clients of an instance send to it appears in results.
const maxResultBytes = 3 << 20

// Inventory knows the instances in the cluster.
type Inventory interface {
	// Instances returns the present state of all instances, which must not be changed.
	Instances() []*agentpb.Instance
}

// Outbox takes news about commands to the Portal.
type Outbox interface {
	// AddControl waits while too much is waiting to be sent. It fails only if the context ends.
	AddControl(ctx context.Context, message *agentpb.AgentMessage) error
}

// Resolver finds out how to connect to an instance.
type Resolver interface {
	Resolve(ctx context.Context, instance *agentpb.Instance) (access.Access, error)
	// Password returns what clients sign in with. The error is access.ErrNoPassword if there
	// is no such thing.
	Password(ctx context.Context, instance *agentpb.Instance) (password secret.Value, version int64, err error)
}

// Dependencies is what a Dispatcher works with.
type Dependencies struct {
	Inventory  Inventory
	Outbox     Outbox
	Resolver   Resolver
	Kubernetes client.Client // asks the API server and not a cache
	Pods       corev1client.PodsGetter
	Metrics    prometheus.Registerer
	Logger     *zap.Logger
}

// executor carries out one type of command.
type executor interface {
	// execute returns the result. An error should be a failure, which says what the user
	// needs to know. The time that there is for the command ends with the context.
	execute(ctx context.Context, work work) (output, error)
}

// output is the result of a command.
type output struct {
	content map[string]any // which the Portal shows
	sealed  []byte         // which only the replica can open that has asked for it
}

// work is a command that has passed all checks.
type work struct {
	command  *agentpb.Command
	instance *agentpb.Instance // as the inventory knows it
	report   func(progress string)
	logger   *zap.Logger
}

// commandType is what the Dispatcher knows about a type of command.
type commandType struct {
	operation engine.Operation
	executor  executor // nil if the Agent does not support it
	// onlyWaits says that the command does next to nothing but watch, for up to an hour.
	onlyWaits bool
}

// instanceKey identifies an instance as people do.
type instanceKey struct {
	kind            agentpb.ResourceKind
	namespace, name string
}

func keyOf(ref *agentpb.InstanceRef) instanceKey {
	return instanceKey{kind: ref.GetKind(), namespace: ref.GetNamespace(), name: ref.GetName()}
}

// Dispatcher runs commands.
type Dispatcher struct {
	inventory Inventory
	outbox    Outbox
	restarter executor
	flusher   executor
	diagnoser executor
	revealer  executor
	rotator   executor
	metrics   metrics
	logger    *zap.Logger

	arrivals chan *agentpb.Command
	workers  chan struct{} // holds one entry for each command that does something
	// diagnostics holds one entry for each diagnostic among them. There is room for one less, so
	// that a few slow diagnostics never keep others from their password, or from a flush.
	diagnostics chan struct{}

	mu       sync.Mutex
	running  map[string]bool // by command ID
	changing map[instanceKey]bool
	results  *resultCache
}

// New returns a Dispatcher that does nothing until Run is called.
func New(settings config.CommandsConfig, dependencies Dependencies) *Dispatcher {
	return &Dispatcher{
		inventory: dependencies.Inventory, outbox: dependencies.Outbox,
		restarter: newRestarter(dependencies.Kubernetes), flusher: newFlusher(dependencies.Resolver, dependencies.Kubernetes),
		diagnoser: newDiagnoser(dependencies.Resolver, dependencies.Kubernetes, dependencies.Pods),
		revealer:  &revealer{resolver: dependencies.Resolver}, rotator: newRotator(dependencies.Kubernetes),
		metrics: newMetrics(dependencies.Metrics), logger: dependencies.Logger.Named("commands"),
		arrivals: make(chan *agentpb.Command), workers: make(chan struct{}, settings.Concurrency),
		diagnostics: make(chan struct{}, max(settings.Concurrency-1, 1)),
		running:     map[string]bool{}, changing: map[instanceKey]bool{},
		results: newResultCache(settings.ResultCacheSize, settings.ResultCacheMaxBytes),
	}
}

// Handle takes a command that has arrived. If the context ends before that is possible, the
// command is lost, and the Portal will send it again.
func (d *Dispatcher) Handle(ctx context.Context, command *agentpb.Command) {
	select {
	case d.arrivals <- command:
	case <-ctx.Done():
	}
}

// Resend queues the results of all commands that finished at t or later once more. The Portal
// may not have received them, and it ignores those that it knows.
func (d *Dispatcher) Resend(ctx context.Context, t time.Time) {
	d.mu.Lock()
	results := d.results.since(t)
	d.mu.Unlock()
	for _, result := range results {
		d.sendResult(ctx, result)
	}
}

// Run runs commands until the context is over. Those that are running then are abandoned. The
// Portal notices when the next Agent connects.
func (d *Dispatcher) Run(ctx context.Context) {
	var running sync.WaitGroup
	defer running.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case command := <-d.arrivals:
			if d.isNew(ctx, command) {
				running.Go(func() { d.process(ctx, command) })
			}
		}
	}
}

// isNew acknowledges a command and reports whether to run it.
func (d *Dispatcher) isNew(ctx context.Context, command *agentpb.Command) bool {
	id := command.GetId()
	if id == "" {
		d.logger.Error("command without an ID ignored")
		return false
	}
	d.mu.Lock()
	result, isRunning := d.results.get(id), d.running[id]
	if result == nil {
		d.running[id] = true
	}
	d.mu.Unlock()
	if result != nil {
		d.logger.Info("finished command arrived again", logging.OperationID(id))
		d.sendResult(ctx, result)
		return false
	}
	d.send(ctx, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_CommandAck{
		CommandAck: &agentpb.CommandAck{CommandId: id, StartedAt: timestamppb.Now()},
	}})
	return !isRunning
}

// process runs a command and reports the result.
func (d *Dispatcher) process(ctx context.Context, command *agentpb.Command) {
	started := time.Now()
	kind := d.typeOf(command)
	ref := command.GetTarget()
	logger := d.logger.With(logging.OperationID(command.GetId()), zap.String("type", string(kind.operation)),
		logging.Instance(ref.GetNamespace(), ref.GetName()))
	logger.Info("command started")

	limited, cancel := context.WithDeadline(ctx, command.GetDeadline().AsTime())
	defer cancel()
	output, err := d.attempt(limited, kind, command, logger)
	if ctx.Err() != nil && err != nil {
		logger.Warn("command abandoned: the agent is stopping")
		return
	}
	isLate := errors.Is(limited.Err(), context.DeadlineExceeded)
	result := newResult(output, err, isLate)
	result.CommandId, result.StartedAt, result.FinishedAt = command.GetId(), timestamppb.New(started), timestamppb.Now()

	d.mu.Lock()
	delete(d.running, command.GetId())
	d.results.add(result, time.Now())
	d.mu.Unlock()
	d.metrics.record(kind.operation, result.GetStatus(), time.Since(started))
	logger.Info("command finished", zap.Stringer("status", result.GetStatus()), zap.Error(err), zap.Duration("duration_seconds", time.Since(started)))
	d.sendResult(ctx, result)
}

// typeOf returns what is known about the type of a command.
func (d *Dispatcher) typeOf(command *agentpb.Command) commandType {
	switch command.GetAction().(type) {
	case *agentpb.Command_Restart:
		return commandType{operation: engine.OperationRestart, executor: d.restarter, onlyWaits: true}
	case *agentpb.Command_Flush:
		return commandType{operation: engine.OperationFlush, executor: d.flusher}
	case *agentpb.Command_Diagnostic:
		return commandType{operation: engine.OperationDiagnostic, executor: d.diagnoser}
	case *agentpb.Command_Reveal:
		return commandType{operation: engine.OperationRevealCredentials, executor: d.revealer}
	case *agentpb.Command_Rotate:
		return commandType{operation: engine.OperationRotateCredentials, executor: d.rotator, onlyWaits: true}
	default: // from a newer Portal
		return commandType{operation: "unknown"}
	}
}

// attempt checks whether a command is possible, and if so waits for its turn and runs it.
func (d *Dispatcher) attempt(
	ctx context.Context, kind commandType, command *agentpb.Command, logger *zap.Logger,
) (result output, err error) {
	if kind.executor == nil {
		return output{}, newRejection(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, "This version of the Agent cannot do this.")
	}
	instance := d.find(command.GetTarget())
	if instance == nil {
		return output{}, newRejection(agentpb.CommandResult_ERROR_CODE_NOT_FOUND, "The instance does not exist in the cluster.")
	}
	if kind.operation.IsMutating() {
		key := keyOf(command.GetTarget())
		if !d.beginChange(key) {
			return output{}, newRejection(agentpb.CommandResult_ERROR_CODE_BUSY, "Something else is being done to this instance.")
		}
		defer d.endChange(key)
	}
	// Whatever only waits must not keep others from their turn. There is at most one such
	// command per instance.
	var turns []chan struct{}
	if kind.operation == engine.OperationDiagnostic {
		turns = append(turns, d.diagnostics)
	}
	if !kind.onlyWaits {
		turns = append(turns, d.workers)
	}
	for _, turn := range turns {
		select {
		case turn <- struct{}{}:
			defer func() { <-turn }()
		case <-ctx.Done():
		}
	}
	if ctx.Err() != nil {
		return output{}, ctx.Err()
	}
	defer func() {
		// A mistake in here must not end the Agent.
		if cause := recover(); cause != nil {
			logger.Error("command panicked", zap.Any("cause", cause), zap.Stack("stack"))
			result, err = output{}, fmt.Errorf("panic: %v", cause)
		}
	}()
	report := func(progress string) {
		logger.Info("command goes on", zap.String("progress", progress))
		d.send(ctx, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_CommandProgress{
			CommandProgress: &agentpb.CommandProgress{CommandId: command.GetId(), Message: progress, At: timestamppb.Now()},
		}})
	}
	return kind.executor.execute(ctx, work{command: command, instance: instance, report: report, logger: logger})
}

// find returns the instance that a command is for, or nil. A later instance of the same name
// is another one.
func (d *Dispatcher) find(ref *agentpb.InstanceRef) *agentpb.Instance {
	for _, instance := range d.inventory.Instances() {
		if found := instance.GetRef(); keyOf(found) == keyOf(ref) && found.GetUid() == ref.GetUid() {
			return instance
		}
	}
	return nil
}

func (d *Dispatcher) beginChange(key instanceKey) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.changing[key] {
		return false
	}
	d.changing[key] = true
	return true
}

func (d *Dispatcher) endChange(key instanceKey) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.changing, key)
}

// newResult describes how a command has ended. isLate says that its time was up.
func newResult(output output, err error, isLate bool) *agentpb.CommandResult {
	if err == nil {
		encoded, invalid := structpb.NewStruct(output.content)
		switch {
		case invalid != nil:
			err = invalid // which would be a mistake in the executor
		case proto.Size(encoded) > maxResultBytes:
			err = newFailure(agentpb.CommandResult_ERROR_CODE_INTERNAL, "The result is too large for the Portal.")
		default:
			return &agentpb.CommandResult{Status: agentpb.CommandResult_STATUS_SUCCEEDED, Result: encoded, Sealed: output.sealed}
		}
	}
	failure := asFailure(err)
	result := &agentpb.CommandResult{ErrorCode: failure.code, ErrorMessage: failure.message}
	switch {
	case failure.isRejection:
		result.Status = agentpb.CommandResult_STATUS_REJECTED
	case isLate:
		result.Status, result.ErrorCode = agentpb.CommandResult_STATUS_TIMED_OUT, agentpb.CommandResult_ERROR_CODE_UNSPECIFIED
		if errors.Is(err, context.DeadlineExceeded) {
			result.ErrorMessage = "The time for this was up before it could begin."
		}
	default:
		result.Status = agentpb.CommandResult_STATUS_FAILED
	}
	return result
}

func (d *Dispatcher) sendResult(ctx context.Context, result *agentpb.CommandResult) {
	d.send(ctx, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_CommandResult{CommandResult: result}})
}

// send queues a message. That fails only if the context ends, and then nobody waits for the
// message any more, or it will be sent again.
func (d *Dispatcher) send(ctx context.Context, message *agentpb.AgentMessage) {
	_ = d.outbox.AddControl(ctx, message)
}

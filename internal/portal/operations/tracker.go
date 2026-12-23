package operations

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/portal/jobs"
)

const (
	// MaxClaim is how many operations Claim returns at most.
	MaxClaim      = 10
	sweepInterval = 5 * time.Second
	scrubInterval = 15 * time.Second

	messageAgentRestarted = "The Agent was restarted meanwhile. Nobody knows how far this had come, so look at the instance."
	messageTimedOut       = "This has taken too long. It may still go on in the cluster."
)

// Tracker follows operations from the moment they are created until they have ended.
type Tracker struct {
	store      *db.Store
	ackTimeout time.Duration
	metrics    metrics
	logger     *zap.Logger
}

// NewTracker returns a Tracker.
func NewTracker(store *db.Store, settings config.OperationsConfig, registerer prometheus.Registerer, logger *zap.Logger) *Tracker {
	return &Tracker{store: store, ackTimeout: settings.AckTimeout, metrics: newMetrics(registerer), logger: logger.Named("operations")}
}

// change is an operation that was just changed. All queries that do so return this.
type change dbgen.StartOperationRow

// Claim returns commands for the operations that wait for a cluster, if connectionID is the
// present connection of its Agent. The caller has to send them, or else to call Return.
func (t *Tracker) Claim(ctx context.Context, clusterID, connectionID string) ([]*agentpb.Command, error) {
	var commands []*agentpb.Command
	err := t.update(ctx, func(tx *db.Tx) ([]change, error) {
		rows, err := tx.ClaimOperations(ctx, dbgen.ClaimOperationsParams{ClusterID: clusterID, ConnectionID: connectionID, MaxRows: MaxClaim})
		if err != nil {
			return nil, err
		}
		slices.SortFunc(rows, func(a, b dbgen.ClaimOperationsRow) int {
			return cmp.Or(a.Operation.CreatedAt.Compare(b.Operation.CreatedAt), cmp.Compare(a.Operation.ID, b.Operation.ID))
		})
		var changes []change
		for _, row := range rows {
			commands = append(commands, t.newCommand(row))
			changes = append(changes, change{row.Operation, row.StatusBefore, row.InstanceNamespace, row.InstanceName, row.TeamID})
		}
		return changes, nil
	})
	return commands, err
}

// newCommand describes an operation to the Agent.
func (t *Tracker) newCommand(row dbgen.ClaimOperationsRow) *agentpb.Command {
	command := &agentpb.Command{
		Id: row.Operation.ID, Deadline: timestamppb.New(row.Operation.Deadline),
		Target: instances.NewRef(row.ResourceKind, row.InstanceNamespace, row.InstanceName, row.ObservedUID),
	}
	var params Params
	if err := json.Unmarshal(row.Operation.Params, &params); err != nil {
		// The Agent refuses a command without an action. To flush everything instead of one
		// database would be much worse.
		t.logger.Error("cannot read the parameters", logging.OperationID(row.Operation.ID), zap.Error(err))
		return command
	}
	switch engine.Operation(row.Operation.Kind) {
	case engine.OperationRestart:
		command.Action = &agentpb.Command_Restart{Restart: &agentpb.RestartCommand{}}
	case engine.OperationFlush:
		flush := &agentpb.FlushCommand{}
		if params.DB != nil {
			flush.Db = new(int32(*params.DB)) //nolint:gosec // It is at most 15.
		}
		command.Action = &agentpb.Command_Flush{Flush: flush}
	case engine.OperationDiagnostic:
		diagnostic, err := newDiagnosticCommand(params)
		if err != nil {
			t.logger.Error("cannot describe the diagnostic", logging.OperationID(row.Operation.ID), zap.Error(err))
			return command
		}
		command.Action = &agentpb.Command_Diagnostic{Diagnostic: diagnostic}
	case engine.OperationRevealCredentials:
		command.Action = &agentpb.Command_Reveal{Reveal: &agentpb.RevealCredentialsCommand{RecipientPublicKey: params.RecipientPublicKey}}
	case engine.OperationRotateCredentials:
		command.Action = &agentpb.Command_Rotate{Rotate: &agentpb.RotateCredentialsCommand{}}
	}
	return command
}

// Return makes the operations wait again whose commands could not be sent.
func (t *Tracker) Return(ctx context.Context, unsent []*agentpb.Command) error {
	ids := make([]string, len(unsent))
	for i, command := range unsent {
		ids[i] = command.GetId()
	}
	return t.update(ctx, func(tx *db.Tx) ([]change, error) {
		rows, err := tx.ReturnOperations(ctx, ids)
		return convert(rows), err
	})
}

// Acknowledge records that the Agent of a cluster has received a command.
func (t *Tracker) Acknowledge(ctx context.Context, clusterID string, ack *agentpb.CommandAck) error {
	return t.record(ctx, ack.GetCommandId(), func(tx *db.Tx) ([]change, error) {
		rows, err := tx.StartOperation(ctx, dbgen.StartOperationParams{ID: ack.GetCommandId(), ClusterID: clusterID})
		return convert(rows), err
	})
}

// progressEntry is an entry of operations.progress.
type progressEntry struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

// AddProgress records how a command is going.
func (t *Tracker) AddProgress(ctx context.Context, clusterID string, progress *agentpb.CommandProgress) error {
	entry, err := json.Marshal(progressEntry{At: progress.GetAt().AsTime(), Message: progress.GetMessage()})
	if err != nil {
		return err
	}
	return t.record(ctx, progress.GetCommandId(), func(tx *db.Tx) ([]change, error) {
		rows, err := tx.AddOperationProgress(ctx, dbgen.AddOperationProgressParams{
			ID: progress.GetCommandId(), ClusterID: clusterID, Entry: db.StorableJSON(entry),
		})
		return convert(rows), err
	})
}

// Finish records the result of a command. It does not matter which replica has sent it.
func (t *Tracker) Finish(ctx context.Context, clusterID string, result *agentpb.CommandResult) error {
	status, errorCode := statusOf(result)
	params := dbgen.FinishOperationParams{
		ID: result.GetCommandId(), ClusterID: clusterID, Status: string(status), ErrorCode: errorCode,
		ErrorMessage: optional(db.StorableText(result.GetErrorMessage())),
	}
	if status == StatusSucceeded && result.GetResult() != nil {
		document, err := json.Marshal(result.GetResult().AsMap())
		if err != nil {
			return err
		}
		params.Result = db.StorableJSON(document)
	}
	if status == StatusSucceeded {
		params.SealedResult = result.GetSealed()
	}
	return t.record(ctx, result.GetCommandId(), func(tx *db.Tx) ([]change, error) {
		rows, err := tx.FinishOperation(ctx, params)
		return convert(rows), err
	})
}

// AbandonOthers ends the operations of a cluster that were sent to another process of its Agent
// than the one with the given session ID. That one is gone, and to begin again could do
// something twice. Only diagnostics are repeated.
func (t *Tracker) AbandonOthers(ctx context.Context, clusterID, sessionID string) error {
	return t.update(ctx, func(tx *db.Tx) ([]change, error) {
		rows, err := tx.FailOperationsOfOtherSessions(ctx, dbgen.FailOperationsOfOtherSessionsParams{
			ClusterID: clusterID, SessionID: sessionID, Message: messageAgentRestarted,
		})
		return convert(rows), err
	})
}

// Jobs returns what has to be done regularly.
func (t *Tracker) Jobs() []jobs.Job {
	return []jobs.Job{
		{Name: "ops-redelivery", Every: sweepInterval, Singleton: true, Run: t.requeueLost},
		{Name: "ops-deadline-sweeper", Every: sweepInterval, Singleton: true, Run: t.timeOut},
		{Name: "sealed-result-scrubber", Every: scrubInterval, Singleton: true, Run: t.scrub},
	}
}

func (t *Tracker) requeueLost(ctx context.Context) error {
	return t.update(ctx, func(tx *db.Tx) ([]change, error) {
		rows, err := tx.RequeueLostOperations(ctx, t.ackTimeout.Seconds())
		return convert(rows), err
	})
}

// scrub deletes sealed credentials that nobody has fetched.
func (t *Tracker) scrub(ctx context.Context) error {
	scrubbed, err := t.store.ScrubSealedResults(ctx)
	if scrubbed > 0 {
		t.logger.Info("sealed credentials deleted that nobody has fetched", zap.Int64("number", scrubbed))
	}
	return err
}

func (t *Tracker) timeOut(ctx context.Context) error {
	return t.update(ctx, func(tx *db.Tx) ([]change, error) {
		rows, err := tx.TimeOutOperations(ctx, messageTimedOut)
		return convert(rows), err
	})
}

// record is update for something that an Agent says about one command. It may know commands
// that nobody else does any more.
func (t *Tracker) record(ctx context.Context, id string, run func(tx *db.Tx) ([]change, error)) error {
	if uuid.Validate(id) != nil {
		t.logger.Warn("news about an impossible operation ignored", zap.String("id", id))
		return nil
	}
	return t.update(ctx, func(tx *db.Tx) ([]change, error) {
		changes, err := run(tx)
		if err == nil && len(changes) == 0 {
			t.logger.Debug("news about an operation ignored: it does not wait for them", logging.OperationID(id))
		}
		return changes, err
	})
}

// update changes operations and tells everybody who has to know.
func (t *Tracker) update(ctx context.Context, run func(tx *db.Tx) ([]change, error)) error {
	var changes []change
	err := t.store.WithTx(ctx, func(tx *db.Tx) (err error) {
		if changes, err = run(tx); err != nil {
			return err
		}
		for _, change := range changes {
			if err := announce(ctx, tx, change); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, change := range changes {
		t.report(change)
	}
	return nil
}

func announce(ctx context.Context, tx *db.Tx, change change) error {
	operation := change.Operation
	if err := publish(ctx, tx, operation, change.TeamID); err != nil {
		return err
	}
	status := Status(operation.Status)
	if status == StatusQueued {
		return events.Notify(ctx, tx.Queries, events.ChannelOps, operation.ClusterID)
	}
	if !status.IsFinal() {
		return nil
	}
	entry := audit.Entry{
		Actor: audit.System, Action: "operation." + operation.Status, Target: audit.Target{Type: "operation", ID: operation.ID, Name: change.InstanceName},
		InstanceID: operation.InstanceID, ClusterID: operation.ClusterID, Details: []audit.Detail{audit.Value("kind", operation.Kind)},
	}
	if change.TeamID != nil {
		entry.TeamID = *change.TeamID
	}
	if operation.ErrorCode != nil {
		entry.Details = append(entry.Details, audit.Value("errorCode", *operation.ErrorCode))
	}
	outcome := audit.Error
	if status == StatusSucceeded {
		outcome = audit.Success
	}
	return audit.RecordEnd(ctx, tx, entry, outcome)
}

// report writes a change of the status to the log, and to the metrics if it was the last.
func (t *Tracker) report(change change) {
	operation := change.Operation
	if operation.Status == change.StatusBefore {
		return
	}
	t.logger.Info("operation "+operation.Status, logging.OperationID(operation.ID), logging.InstanceID(operation.InstanceID),
		logging.Instance(change.InstanceNamespace, change.InstanceName), zap.String("kind", operation.Kind),
		zap.String("from", change.StatusBefore), zap.String("to", operation.Status), zap.Stringp("error_code", operation.ErrorCode),
		zap.Stringp("error", operation.ErrorMessage))
	if Status(operation.Status).IsFinal() {
		t.metrics.record(operation)
	}
}

// changeRow is what the queries return.
type changeRow interface {
	dbgen.ReturnOperationsRow | dbgen.StartOperationRow | dbgen.AddOperationProgressRow | dbgen.FinishOperationRow |
		dbgen.FailOperationsOfOtherSessionsRow | dbgen.RequeueLostOperationsRow | dbgen.TimeOutOperationsRow
}

func convert[Row changeRow](rows []Row) []change {
	changes := make([]change, len(rows))
	for i, row := range rows {
		changes[i] = change(row)
	}
	return changes
}

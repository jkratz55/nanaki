package operations

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// timeLimits says how long an operation may take, from its creation (SPEC §6.11).
var timeLimits = map[engine.Operation]time.Duration{
	engine.OperationRestart: 30 * time.Minute,
	engine.OperationFlush:   2 * time.Minute,

	engine.OperationDiagnostic: 30 * time.Second,

	engine.OperationRevealCredentials: 15 * time.Second,
	engine.OperationRotateCredentials: 45 * time.Minute, // The instance may have to finish something else first.
}

// maxOpenDiagnostics is how many diagnostics of an instance may wait or run at a time.
const maxOpenDiagnostics = 5

// Request is a request for an operation.
type Request struct {
	Kind   engine.Operation
	Params Params
	// ConfirmName has to be the name of the instance if the operation could do harm.
	ConfirmName string
}

// Create puts an operation on an instance into the queue. The caller has made sure that the
// user is allowed to do this.
func Create(ctx context.Context, tx *db.Tx, by audit.Source, instanceID string, request Request) (dbgen.Operation, error) {
	row, err := tx.GetInstance(ctx, instanceID)
	if err != nil {
		return dbgen.Operation{}, err
	}
	params, err := check(ctx, tx.Queries, row, request)
	if err != nil {
		return dbgen.Operation{}, err
	}
	if err := limitDiagnostics(ctx, tx.Queries, instanceID, request.Kind); err != nil {
		return dbgen.Operation{}, err
	}
	instance := row.Instance
	operation, err := tx.InsertOperation(ctx, dbgen.InsertOperationParams{
		ID: naming.NewID(), InstanceID: instance.ID, ClusterID: instance.ClusterID, Kind: string(request.Kind), Params: params,
		RequestedBy: optional(by.Actor.UserID), Seconds: timeLimits[request.Kind].Seconds(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return operation, problem.New(problem.CodeOperationInProgress, "Something else is being done to this instance. Wait until it has finished.")
	}
	if err != nil {
		return operation, err
	}
	details := []audit.Detail{audit.Value("operationId", operation.ID)}
	if request.Params.DB != nil {
		details = append(details, audit.Value("db", *request.Params.DB))
	}
	if request.Kind == engine.OperationDiagnostic {
		details = append(details, audit.Value("diagnostic", request.Params.Diagnostic))
	}
	entry := by.Entry("operation."+string(request.Kind), audit.Target{Type: "instance", ID: instance.ID, Name: instance.Name}, details...)
	entry.InstanceID, entry.ClusterID = instance.ID, instance.ClusterID
	if instance.TeamID != nil {
		entry.TeamID = *instance.TeamID
	}
	if err := audit.Record(ctx, tx, entry); err != nil {
		return operation, err
	}
	if err := publish(ctx, tx, operation, instance.TeamID); err != nil {
		return operation, err
	}
	return operation, events.Notify(ctx, tx.Queries, events.ChannelOps, operation.ClusterID)
}

// limitDiagnostics keeps an instance from occupying the Agent, which does only a few things at
// a time for all teams. If two requests arrive at the same moment, there may be one more.
func limitDiagnostics(ctx context.Context, queries *dbgen.Queries, instanceID string, kind engine.Operation) error {
	if kind != engine.OperationDiagnostic {
		return nil
	}
	open, err := queries.CountOpenDiagnostics(ctx, instanceID)
	if err == nil && open >= maxOpenDiagnostics {
		err = problem.New(problem.CodeOperationInProgress, "Several diagnostics of this instance are still running. Wait until one has finished.")
	}
	return err
}

// check returns the parameters to store, or an error if the request is not possible.
func check(ctx context.Context, queries *dbgen.Queries, row dbgen.GetInstanceRow, request Request) ([]byte, error) {
	instance := row.Instance
	if !engine.SupportsOperation(engine.ResourceKind(instance.ResourceKind), instance.Managed, request.Kind) {
		return nil, problem.Invalid(instancespec.FieldError{Field: "kind", Code: problem.FieldInvalid, Message: "is not possible for this instance"})
	}
	diagnostic := request.Params.Diagnostic
	if request.Kind == engine.OperationDiagnostic && diagnostic != "" &&
		!engine.SupportsDiagnostic(instancespec.Engine(instance.Engine), diagnostic) {
		return nil, problem.New(problem.CodeNoSuchDiagnostic, "This diagnostic does not exist for this instance.")
	}
	params, err := request.Params.encode(request.Kind)
	if err != nil {
		return nil, err
	}
	needsName, err := needsConfirmation(ctx, queries, instance, request.Kind)
	if err != nil {
		return nil, err
	}
	if needsName && request.ConfirmName != instance.Name {
		return nil, problem.New(problem.CodeConfirmationMismatch, "This is not the name of the instance.")
	}
	if !row.ClusterConnected {
		return nil, problem.New(problem.CodeClusterOffline, "The cluster is not connected at the moment.")
	}
	if instance.Observed == nil {
		return nil, problem.New(problem.CodeClusterOffline, "The instance is not in the cluster at the moment.")
	}
	return params, nil
}

// needsConfirmation reports whether the user has to type the name of the instance first.
func needsConfirmation(ctx context.Context, queries *dbgen.Queries, instance dbgen.Instance, kind engine.Operation) (bool, error) {
	if kind != engine.OperationRestart {
		return kind.IsMutating(), nil
	}
	if instance.EnvironmentID == nil {
		return false, nil
	}
	environment, err := queries.GetEnvironment(ctx, *instance.EnvironmentID)
	return environment.Settings.Production, err
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// publish announces that an operation is new or has changed.
func publish(ctx context.Context, tx *db.Tx, operation dbgen.Operation, teamID *string) error {
	event := events.Event{Type: events.OperationUpdated, ID: operation.ID, ClusterID: operation.ClusterID}
	if teamID != nil {
		event.TeamID = *teamID
	}
	return events.Publish(ctx, tx, event)
}

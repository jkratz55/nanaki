package instances

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"golang.org/x/mod/semver"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// The types of change requests.
const (
	TypeCreate = "create"
	TypeUpdate = "update"
	TypeDelete = "delete"
)

// Provisioner turns what people want into change requests, which the GitOps worker then
// carries out (SPEC §14.4). Its transactions lock, in this order: the Dragonfly licence,
// the versions, the instance, the environment, the team.
type Provisioner struct {
	limits config.DragonflyConfig
}

// NewProvisioner returns a Provisioner that keeps to the limits of the Dragonfly licence.
func NewProvisioner(limits config.DragonflyConfig) *Provisioner {
	return &Provisioner{limits: limits}
}

// Submission is what has come of a request.
type Submission struct {
	InstanceID string
	ChangeID   string // empty if there was nothing to change
	Warnings   []Warning
}

// PreviewNew says what would become of a request for an instance.
func (p *Provisioner) PreviewNew(ctx context.Context, queries *dbgen.Queries, in NewInstance) (Preview, error) {
	plan, err := planNew(ctx, queries, p.limits, in)
	return plan.preview(false, false), err
}

// PreviewChange says what would become of a request to change an instance. It does not
// insist on what people confirm only when they submit it.
func (p *Provisioner) PreviewChange(ctx context.Context, queries *dbgen.Queries, id string, in Change) (Preview, error) {
	row, err := queries.GetInstance(ctx, id)
	if _, err := edit.Found(row, err, "instance"); err != nil {
		return Preview{}, err
	}
	if err := requireChangeable(ctx, queries, row.Instance); err != nil {
		return Preview{}, err
	}
	plan, err := planChange(ctx, queries, p.limits, row.Instance, in)
	return plan.preview(row.Instance.ManifestDrift, in.RenderAgain), err
}

// Create records an instance and the change request that provisions it.
func (p *Provisioner) Create(ctx context.Context, tx *db.Tx, by audit.Source, in NewInstance) (Submission, error) {
	if err := lockCatalog(ctx, tx, in.Engine); err != nil {
		return Submission{}, err
	}
	if err := tx.LockEnvironmentForUse(ctx, in.EnvironmentID); err != nil {
		return Submission{}, err
	}
	if err := tx.LockTeamForUse(ctx, in.TeamID); err != nil {
		return Submission{}, err
	}
	plan, err := planNew(ctx, tx.Queries, p.limits, in)
	if err != nil {
		return Submission{}, err
	}
	if err := plan.err(); err != nil {
		return Submission{}, err
	}
	row := dbgen.Instance{}
	if err := SetDesired(ctx, tx, &row, plan.spec); err != nil {
		return Submission{}, err
	}
	row, err = tx.InsertManagedInstance(ctx, dbgen.InsertManagedInstanceParams{
		ID: naming.NewID(), ClusterID: plan.environment.ClusterID, EnvironmentID: &plan.environment.ID, Namespace: plan.namespace(),
		Name: in.Name, Engine: in.Engine, ResourceKind: resourceKind(in.Engine), TeamID: row.TeamID, CostCenterID: row.CostCenterID,
		DesiredSpec: row.DesiredSpec, Version: row.Version, MemoryMb: row.MemoryMb, Replicas: row.Replicas, Vcpus: row.Vcpus,
		CreatedBy: optional(by.Actor.UserID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Submission{}, problem.NameTaken("instance", in.Name)
	}
	if err != nil {
		return Submission{}, err
	}
	if err := announce(ctx, tx, row, row); err != nil {
		return Submission{}, err
	}
	return p.submit(ctx, tx, by, row, plan, dbgen.InsertChangeRequestParams{Type: TypeCreate, SpecAfter: &plan.spec, Reason: in.Reason})
}

// resourceKind returns what a managed instance is in the cluster.
func resourceKind(engine instancespec.Engine) string {
	if engine == instancespec.EngineRedis {
		return KindRedisInstance
	}
	return "dragonfly"
}

// lockCatalog makes sure that nobody changes a version, or takes what is left of the
// licence, while a request is worked out.
func lockCatalog(ctx context.Context, tx *db.Tx, engine instancespec.Engine) error {
	if engine == instancespec.EngineDragonfly {
		if err := tx.LockDragonflyLicence(ctx); err != nil {
			return err
		}
	}
	return tx.LockVersionsForUse(ctx)
}

// Update records a change request for an instance. etag is that of the spec that the
// request is based on. current is the instance as the caller knows it.
func (p *Provisioner) Update(
	ctx context.Context, tx *db.Tx, by audit.Source, current dbgen.Instance, etag string, in Change,
) (Submission, error) {
	if err := lockCatalog(ctx, tx, current.Engine); err != nil {
		return Submission{}, err
	}
	row, err := tx.LockInstance(ctx, current.ID)
	if row, err = edit.Found(row, err, "instance"); err != nil {
		return Submission{}, err
	}
	if err := requireChangeable(ctx, tx.Queries, row); err != nil {
		return Submission{}, err
	}
	if err := checkETag(etag, *row.DesiredSpec); err != nil {
		return Submission{}, err
	}
	return p.update(ctx, tx, by, row, in)
}

// update changes an instance that is locked and may be changed.
func (p *Provisioner) update(ctx context.Context, tx *db.Tx, by audit.Source, row dbgen.Instance, in Change) (Submission, error) {
	if in.TeamID != nil {
		if err := tx.LockTeamForUse(ctx, *in.TeamID); err != nil {
			return Submission{}, err
		}
	}
	plan, err := planChange(ctx, tx.Queries, p.limits, row, in)
	if err != nil {
		return Submission{}, err
	}
	overwrites := row.ManifestDrift && in.OverwriteManualEdits
	if plan.isUnchanged() && len(plan.fields) == 0 && !overwrites && !in.RenderAgain {
		return Submission{InstanceID: row.ID}, nil
	}
	if row.ManifestDrift && !in.OverwriteManualEdits {
		return Submission{}, problem.New(problem.CodeManifestDrift,
			"The instance was edited in the fleet repository by hand. Confirm that this is to be overwritten.")
	}
	if plan.spec.TLS != row.DesiredSpec.TLS && !in.AcknowledgeTLSChange {
		plan.fields = append(plan.fields, instancespec.FieldError{
			Field: "acknowledgeTlsChange", Code: problem.FieldRequired, Message: "must be true: clients have to connect differently from then on",
		})
	}
	if losesData(consequences(*row.DesiredSpec, plan.spec, overwrites, in.RenderAgain)) && !in.AcknowledgeDataLoss {
		plan.fields = append(plan.fields, instancespec.FieldError{
			Field: "acknowledgeDataLoss", Code: problem.FieldRequired, Message: "must be true: all data of the instance will be lost",
		})
	}
	if err := plan.err(); err != nil {
		return Submission{}, err
	}
	if err := CheckNamespace(row, plan.environment); err != nil {
		return Submission{}, err
	}
	return p.submit(ctx, tx, by, row, plan, dbgen.InsertChangeRequestParams{
		Type: TypeUpdate, SpecBefore: row.DesiredSpec, SpecAfter: &plan.spec, OverwriteManualEdits: in.OverwriteManualEdits, Reason: in.Reason,
	})
}

// CheckNamespace returns an error if an environment would render an instance into another
// namespace than the one that it is in. Argo CD would delete the instance there with its data, and
// create an empty one. It happens if an environment was entered again with other settings.
func CheckNamespace(row dbgen.Instance, environment dbgen.Environment) error {
	namespace := environment.Settings.ForEngine(row.Engine).Namespace
	if namespace == row.Namespace {
		return nil
	}
	return problem.InvalidState("The instance is in the namespace " + row.Namespace + ", but its environment uses " + namespace +
		" now. An administrator has to correct the environment first; otherwise the instance would lose its data.")
}

// Delete records the change request that deletes an instance. confirmName has to be its
// name.
func (p *Provisioner) Delete(
	ctx context.Context, tx *db.Tx, by audit.Source, id, confirmName, reason string,
) (Submission, error) {
	row, err := tx.LockInstance(ctx, id)
	if row, err = edit.Found(row, err, "instance"); err != nil {
		return Submission{}, err
	}
	if err := requireChangeable(ctx, tx.Queries, row); err != nil {
		return Submission{}, err
	}
	if confirmName != row.Name {
		return Submission{}, problem.New(problem.CodeConfirmationMismatch, "This is not the name of the instance.")
	}
	return p.delete(ctx, tx, by, row, reason)
}

func (p *Provisioner) delete(
	ctx context.Context, tx *db.Tx, by audit.Source, row dbgen.Instance, reason string,
) (Submission, error) {
	environment, err := tx.GetEnvironment(ctx, value(row.EnvironmentID))
	if err != nil {
		return Submission{}, err
	}
	return p.submit(ctx, tx, by, row, plan{environment: environment}, dbgen.InsertChangeRequestParams{
		Type: TypeDelete, SpecBefore: row.DesiredSpec, Reason: reason,
	})
}

// Retry submits a failed change request again, as a new one. An instance that was never
// created becomes a new one too. For an update, only what the old request was going to
// change is changed, and not what others have changed since.
func (p *Provisioner) Retry(
	ctx context.Context, tx *db.Tx, by audit.Source, failed dbgen.ChangeRequest, isAdmin bool,
) (Submission, error) {
	if failed.Status != "failed" {
		return Submission{}, problem.InvalidState("Only a change request that has failed can be tried again. This one is " + failed.Status + ".")
	}
	submission, err := p.resubmit(ctx, tx, by, failed, isAdmin)
	if err != nil || submission.ChangeID != "" {
		return submission, err
	}
	return submission, problem.InvalidState("The instance is already as this change request wanted it.")
}

func (p *Provisioner) resubmit(
	ctx context.Context, tx *db.Tx, by audit.Source, failed dbgen.ChangeRequest, isAdmin bool,
) (Submission, error) {
	if failed.Type == TypeCreate {
		again, err := newInstanceFrom(ctx, tx.Queries, *failed.SpecAfter)
		if err != nil {
			return Submission{}, err
		}
		again.Reason = failed.Reason
		return p.Create(ctx, tx, by, again)
	}
	if failed.Type == TypeUpdate {
		if err := lockCatalog(ctx, tx, failed.SpecAfter.Engine); err != nil {
			return Submission{}, err
		}
	}
	row, err := tx.LockInstance(ctx, failed.InstanceID)
	if row, err = edit.Found(row, err, "instance"); err != nil {
		return Submission{}, err
	}
	if err := requireChangeable(ctx, tx.Queries, row); err != nil {
		return Submission{}, err
	}
	if failed.Type == TypeDelete {
		return p.delete(ctx, tx, by, row, failed.Reason)
	}
	again := changeBetween(*failed.SpecBefore, *failed.SpecAfter, row.DesiredSpec.Config)
	if failed.SpecBefore.Team != failed.SpecAfter.Team {
		if again.TeamID, err = idOf(tx.FindTeam(ctx, failed.SpecAfter.Team)); err != nil {
			return Submission{}, err
		}
	}
	if failed.SpecBefore.CostCenter != failed.SpecAfter.CostCenter {
		if again.CostCenterID, err = idOf(tx.FindCostCenter(ctx, failed.SpecAfter.CostCenter)); err != nil {
			return Submission{}, err
		}
	}
	again.AllowDowngrade = isAdmin && semver.Compare("v"+failed.SpecAfter.Version, "v"+failed.SpecBefore.Version) < 0
	// Nothing else can have been the purpose of a request that changes nothing.
	again.RenderAgain = isAdmin && !failed.OverwriteManualEdits && len(Compare(failed.SpecBefore, failed.SpecAfter)) == 0
	again.OverwriteManualEdits, again.Reason = failed.OverwriteManualEdits, failed.Reason
	again.AcknowledgeTLSChange, again.AcknowledgeDataLoss = true, true // They were when it was requested.
	return p.update(ctx, tx, by, row, again)
}

// requireChangeable returns an error unless a change request for the instance is possible.
func requireChangeable(ctx context.Context, queries *dbgen.Queries, row dbgen.Instance) error {
	if !row.Managed || row.DesiredSpec == nil {
		return problem.New(problem.CodeNotManaged, "Nanaki does not manage this instance.")
	}
	if !Status(row.Status).AllowsChanges() {
		return problem.InvalidState("The instance is " + row.Status + " and cannot be changed.")
	}
	isOpen, err := queries.HasOpenChange(ctx, row.ID)
	if err != nil {
		return err
	}
	if isOpen {
		return changeInProgress()
	}
	return nil
}

func changeInProgress() error {
	return problem.New(problem.CodeChangeInProgress, "Another change of this instance is waiting to be merged.")
}

// submit records a change request and wakes the GitOps worker.
func (p *Provisioner) submit(
	ctx context.Context, tx *db.Tx, by audit.Source, row dbgen.Instance, plan plan, request dbgen.InsertChangeRequestParams,
) (Submission, error) {
	request.ID, request.InstanceID, request.RequestedBy = naming.NewID(), row.ID, optional(by.Actor.UserID)
	request.MergePolicy = string(plan.environment.Settings.MergePolicy)
	if _, err := tx.InsertChangeRequest(ctx, request); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = changeInProgress()
		}
		return Submission{}, err
	}
	details := []audit.Detail{audit.Value("changeRequestId", request.ID)}
	if request.Reason != "" {
		details = append(details, audit.Value("reason", request.Reason))
	}
	if request.Type != TypeDelete {
		details = append(details, detailsOf(Compare(request.SpecBefore, request.SpecAfter))...)
	}
	if request.OverwriteManualEdits {
		details = append(details, audit.Value("overwritesManualEdits", true))
	}
	if losesData(ConsequencesOf(dbgen.ChangeRequest{
		Type: request.Type, SpecBefore: request.SpecBefore, SpecAfter: request.SpecAfter, OverwriteManualEdits: request.OverwriteManualEdits,
	})) {
		details = append(details, audit.Value("losesData", true))
	}
	entry := by.Entry("instance."+request.Type, audit.Target{Type: "instance", ID: row.ID, Name: row.Name}, details...)
	entry.InstanceID, entry.TeamID, entry.ClusterID = row.ID, value(row.TeamID), row.ClusterID
	if err := audit.Record(ctx, tx, entry); err != nil {
		return Submission{}, err
	}
	if err := AnnounceChange(ctx, tx, row, request.ID); err != nil {
		return Submission{}, err
	}
	return Submission{InstanceID: row.ID, ChangeID: request.ID, Warnings: plan.warnings()},
		events.Notify(ctx, tx.Queries, events.ChannelChanges, "")
}

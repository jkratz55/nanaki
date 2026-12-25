package gitops

import (
	"context"
	"errors"
	"path"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// task is a change request that this replica has claimed, as of when it last heard of it.
// Handlers build on it, one for each status.
type task struct {
	*Worker
	change    dbgen.ChangeRequest
	instance  dbgen.Instance
	cluster   string // its name
	requester string // e-mail address; empty if it is not known
	log       *zap.Logger
	// foundEdits is whether the file turned out to be edited by hand.
	foundEdits bool
}

// newTask reads what belongs to a change request.
func newTask(ctx context.Context, worker *Worker, change dbgen.ChangeRequest) (*task, error) {
	t := &task{Worker: worker, change: change}
	t.log = worker.logger.With(logging.ChangeID(change.ID), logging.InstanceID(change.InstanceID))
	row, err := worker.store.GetInstance(ctx, change.InstanceID)
	if err != nil {
		return t, err
	}
	t.instance = row.Instance
	if t.cluster, err = worker.store.GetClusterName(ctx, t.instance.ClusterID); err != nil {
		return t, err
	}
	if change.RequestedBy != nil {
		t.requester, err = worker.store.GetUserEmail(ctx, *change.RequestedBy)
	}
	return t, err
}

// run does what the status of the change request calls for, but first what people do. It
// returns when to look at it again.
func (t *task) run(ctx context.Context) (time.Duration, error) {
	status := Status(t.change.Status)
	if t.change.RequestedAction != nil && status != StatusMerged {
		return 0, withdrawal{t}.run(ctx)
	}
	switch status {
	case StatusPending:
		return proposal{t}.run(ctx)
	case StatusMerged:
		return arrival{t}.run(ctx)
	default:
		return review{t}.run(ctx)
	}
}

// file returns the path of the instance's file in the repository.
func (t *task) file() string {
	if t.instance.GitPath != nil {
		return *t.instance.GitPath
	}
	return path.Join(t.settings.BasePath, t.cluster, string(t.instance.Engine), t.instance.Name+".yaml")
}

// checkName fails if the change request would take over something in the cluster that has the
// name already. Argo CD does not ask to whom a resource belongs.
func (t *task) checkName() error {
	if t.change.Type != instances.TypeCreate || t.instance.ForeignObserved == nil {
		return nil
	}
	return failure{"name_in_use", "Something that Nanaki does not manage has this name in the namespace " + t.instance.Namespace + " already."}
}

func (t *task) branch() string { return BranchPrefix + t.change.ID }

func (t *task) description() description {
	return description{change: t.change, instance: t.instance, requester: t.requester, portalURL: t.settings.PortalURL}
}

// save stores what a handler has found out. The change request stays in its status.
func (t *task) save(ctx context.Context, edit func(next *dbgen.ChangeRequest)) error {
	return t.update(ctx, t.change.Status, edit, nil)
}

// enter moves the change request to another status. edit may be nil.
func (t *task) enter(ctx context.Context, status Status, edit func(next *dbgen.ChangeRequest), details ...audit.Detail) error {
	return t.enterAs(ctx, status, defaultAction(status), edit, details...)
}

// defaultAction is what the audit log calls the change to a status.
func defaultAction(status Status) string {
	if status == StatusOpen || status == StatusAwaitingApproval {
		return "change_request.pr_opened"
	}
	return "change_request." + string(status)
}

// enterAs is enter for a change that the audit log has another name for.
func (t *task) enterAs(
	ctx context.Context, status Status, action string, edit func(next *dbgen.ChangeRequest), details ...audit.Detail,
) error {
	before := t.change
	if status.isClosed() { // Nothing is waiting for a merge any more.
		t.change.MergeBlockedReason = nil
	}
	var superseded []dbgen.ChangeRequest
	err := t.update(ctx, string(status), edit, func(tx *db.Tx, instance *dbgen.Instance) error {
		if err := t.apply(ctx, tx, instance); err != nil {
			return err
		}
		if status == StatusApplied && t.change.Type == instances.TypeDelete {
			var err error
			superseded, err = tx.SupersedeMergedChanges(ctx, dbgen.SupersedeMergedChangesParams{
				InstanceID: instance.ID, ExceptID: t.change.ID,
			})
			if err != nil {
				return err
			}
		}
		for _, change := range superseded {
			if err := t.record(ctx, tx, *instance, change.ID, defaultAction(StatusSuperseded)); err != nil {
				return err
			}
		}
		return t.record(ctx, tx, *instance, t.change.ID, action, details...)
	})
	if err != nil {
		t.change = before
		return err
	}
	for _, change := range superseded {
		t.metrics.record(StatusMerged, change)
	}
	t.metrics.record(Status(before.Status), t.change)
	t.log.Info("change request "+string(status), zap.String("from", before.Status), zap.String("to", string(status)),
		zap.Int64p("pr_id", t.change.PRID), zap.Stringp("reason", t.change.Error))
	return nil
}

// update writes the change request, unless it is not this replica's any more, and then the
// instance as change leaves it. The status of the instance follows by itself.
func (t *task) update(
	ctx context.Context, status string, edit func(next *dbgen.ChangeRequest), change func(tx *db.Tx, instance *dbgen.Instance) error,
) error {
	next := t.change
	if edit != nil {
		edit(&next)
	}
	return t.store.WithTx(ctx, func(tx *db.Tx) error {
		before, err := tx.LockInstance(ctx, t.change.InstanceID)
		if err != nil {
			return err
		}
		saved, err := tx.SaveChangeRequest(ctx, dbgen.SaveChangeRequestParams{
			ID: next.ID, ExpectedStatus: t.change.Status, LockedBy: t.settings.ReplicaID, Status: status,
			RenderInputs: next.RenderInputs, Branch: next.Branch, BaseCommit: next.BaseCommit, CommitSha: next.CommitSha,
			MergeCommit: next.MergeCommit, PRID: next.PRID, PRURL: next.PRURL, PRVersion: next.PRVersion,
			MergeBlockedReason: next.MergeBlockedReason, Conflicts: next.Conflicts, Error: next.Error,
			ApprovalSource: next.ApprovalSource, BitbucketApprover: next.BitbucketApprover,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errLost
		}
		if err != nil {
			return err
		}
		t.change = saved
		after := before
		if change != nil {
			if err := change(tx, &after); err != nil {
				return err
			}
		}
		if err := instances.SaveDesired(ctx, tx, before, after); err != nil {
			return err
		}
		t.instance = after
		return instances.AnnounceChange(ctx, tx, after, t.change.ID)
	})
}

// apply makes the instance follow its change request. As soon as something is merged, it is
// the desired state, on which the next change builds.
func (t *task) apply(ctx context.Context, tx *db.Tx, instance *dbgen.Instance) error {
	switch Status(t.change.Status) {
	case StatusMerged:
		if t.change.MergeCommit != nil {
			instance.GitCommit = t.change.MergeCommit
		}
		instance.GitPath, instance.GitPresent = new(t.file()), t.change.Type != instances.TypeDelete
		if t.change.Type != instances.TypeDelete {
			instance.RenderInputs, instance.ManifestDrift = t.change.RenderInputs, false
			if err := instances.SetDesired(ctx, tx, instance, *t.change.SpecAfter); err != nil {
				return err
			}
		}
		return events.Notify(ctx, tx.Queries, events.ChannelFleet, "")
	case StatusApplied:
		if t.change.Type == instances.TypeDelete {
			instance.DeletedAt = new(t.clock.Now())
		}
	case StatusFailed:
		instance.ManifestDrift = instance.ManifestDrift || t.foundEdits
	}
	return nil
}

// record writes to the audit log what the worker has done to a change request.
func (t *task) record(
	ctx context.Context, tx *db.Tx, instance dbgen.Instance, id, action string, details ...audit.Detail,
) error {
	entry := audit.Entry{
		Actor: audit.System, Action: action, Target: audit.Target{Type: targetType, ID: id, Name: instance.Name},
		InstanceID: instance.ID, ClusterID: instance.ClusterID, Details: details,
	}
	if instance.TeamID != nil {
		entry.TeamID = *instance.TeamID
	}
	outcome := audit.Success
	if action == "change_request."+string(StatusFailed) {
		outcome = audit.Error
	}
	return audit.RecordEnd(ctx, tx, entry, outcome)
}

// cleanUp removes the branch when nobody needs it any more. If that fails, nothing worse
// happens than that a branch is left over.
func (t *task) cleanUp(ctx context.Context) {
	if err := t.repo.DeleteRemoteBranch(ctx, t.branch()); err != nil {
		t.log.Warn("branch not deleted", zap.String("branch", t.branch()), zap.Error(err))
	}
}

// withdraw declines the pull request, if there is an open one, and deletes the branch. It
// returns the pull request if it was merged in the meantime, which is final.
func (t *task) withdraw(ctx context.Context, comment string) (merged *PullRequest, err error) {
	pull, err := t.findPullRequest(ctx)
	if err != nil {
		return nil, err
	}
	if pull != nil && pull.State == PullRequestMerged {
		return pull, nil
	}
	if pull != nil && pull.State == PullRequestOpen {
		if err := t.pulls.Decline(ctx, pull.ID, pull.Version, comment); err != nil {
			return nil, err
		}
	}
	return nil, t.repo.DeleteRemoteBranch(ctx, t.branch())
}

// findPullRequest returns nil if there is none, or none any more.
func (t *task) findPullRequest(ctx context.Context) (*PullRequest, error) {
	if t.change.PRID == nil {
		return t.pulls.FindOpenByBranch(ctx, t.branch())
	}
	pull, err := t.pulls.Get(ctx, *t.change.PRID)
	if errors.Is(err, ErrUnknownPullRequest) {
		return nil, nil //nolint:nilnil // Documented above.
	}
	if err != nil {
		return nil, err
	}
	return &pull, nil
}

// enterMerged records that the pull request is merged. approval may be the zero value.
func (t *task) enterMerged(ctx context.Context, pull PullRequest, approval Approval) error {
	details := []audit.Detail{audit.Value("pullRequest", pull.ID)}
	if approval.Approver != "" {
		details = append(details, audit.Value("approver", approval.Approver))
	}
	return t.enter(ctx, StatusMerged, func(next *dbgen.ChangeRequest) {
		next.PRVersion, next.MergeBlockedReason = new(int32(pull.Version)), nil //nolint:gosec // A small number.
		next.MergeCommit = nil
		if pull.MergeCommit != "" {
			next.MergeCommit = &pull.MergeCommit
		}
		if approval.Source != "" {
			next.ApprovalSource = &approval.Source
		}
		if approval.Approver != "" {
			next.BitbucketApprover = &approval.Approver
		}
	}, details...)
}

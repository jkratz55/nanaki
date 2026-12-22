package gitops

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

const targetType = "change_request"

// Decision is what somebody has decided about a change request in the Portal. The worker
// carries it out (SPEC §13.6.6).
type Decision struct {
	Change   dbgen.ChangeRequest
	Instance dbgen.Instance
	Comment  string
}

// Approve lets the worker merge the pull request.
func (d Decision) Approve(ctx context.Context, tx *db.Tx, by audit.Source) error {
	_, err := tx.ApproveChangeRequest(ctx, dbgen.ApproveChangeRequestParams{
		ID: d.Change.ID, ApprovedBy: by.Actor.UserID, Comment: d.comment(),
	})
	return d.finish(ctx, tx, by, "change.approve", err)
}

// Reject makes the worker decline the pull request.
func (d Decision) Reject(ctx context.Context, tx *db.Tx, by audit.Source) error {
	_, err := tx.RejectChangeRequest(ctx, dbgen.RejectChangeRequestParams{
		ID: d.Change.ID, DecidedBy: by.Actor.UserID, Comment: d.comment(),
	})
	return d.finish(ctx, tx, by, "change.reject", err)
}

// Cancel ends the change request at once if the worker has not begun with it, and
// otherwise makes the worker end it.
func (d Decision) Cancel(ctx context.Context, tx *db.Tx, by audit.Source) error {
	// The status of the instance may follow, and its row has to be locked first.
	instance, err := tx.LockInstance(ctx, d.Instance.ID)
	if err != nil {
		return err
	}
	_, err = tx.CancelUntouchedChangeRequest(ctx, dbgen.CancelUntouchedChangeRequestParams{
		ID: d.Change.ID, DecidedBy: by.Actor.UserID,
	})
	switch {
	case err == nil:
		if err := instances.SaveDesired(ctx, tx, instance, instance); err != nil {
			return err
		}
	case errors.Is(err, pgx.ErrNoRows):
		_, err = tx.CancelChangeRequest(ctx, dbgen.CancelChangeRequestParams{ID: d.Change.ID, DecidedBy: by.Actor.UserID})
	}
	return d.finish(ctx, tx, by, "change.cancel", err)
}

func (d Decision) comment() *string {
	if d.Comment == "" {
		return nil
	}
	return &d.Comment
}

// finish records and announces the decision, unless it came too late.
func (d Decision) finish(ctx context.Context, tx *db.Tx, by audit.Source, action string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		status, err := tx.FindChangeStatus(ctx, d.Change.ID)
		if err != nil {
			return err
		}
		return problem.InvalidState("This is not possible any more. The change request is " + status + ", or somebody has already decided about it.")
	}
	if err != nil {
		return err
	}
	var details []audit.Detail
	if d.Comment != "" {
		details = append(details, audit.Value("comment", d.Comment))
	}
	entry := by.Entry(action, audit.Target{Type: targetType, ID: d.Change.ID, Name: d.Instance.Name}, details...)
	entry.InstanceID, entry.ClusterID = d.Instance.ID, d.Instance.ClusterID
	if d.Instance.TeamID != nil {
		entry.TeamID = *d.Instance.TeamID
	}
	if err := audit.Record(ctx, tx, entry); err != nil {
		return err
	}
	if err := instances.AnnounceChange(ctx, tx, d.Instance, d.Change.ID); err != nil {
		return err
	}
	return events.Notify(ctx, tx.Queries, events.ChannelChanges, "")
}

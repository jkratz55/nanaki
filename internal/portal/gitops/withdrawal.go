package gitops

import (
	"context"

	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/portal/audit"
)

const actionReject = "reject"

// withdrawal handles a change request that somebody has cancelled or rejected.
type withdrawal struct{ *task }

// run closes the pull request and then the change request. If it was merged before, there
// is nothing left to withdraw.
func (w withdrawal) run(ctx context.Context) error {
	status, comment := StatusCancelled, "Cancelled in Nanaki"
	if *w.change.RequestedAction == actionReject {
		status, comment = StatusDeclined, "Rejected in Nanaki"
	}
	decider := ""
	if w.change.DecidedBy != nil {
		email, err := w.store.GetUserEmail(ctx, *w.change.DecidedBy)
		if err != nil {
			return err
		}
		decider = email
		comment += " by " + inline(email)
	}
	if status == StatusDeclined && w.change.DecisionComment != nil { // Otherwise it may be that of an approval.
		comment += ": " + inline(*w.change.DecisionComment)
	}
	merged, err := w.withdraw(ctx, comment)
	if err != nil {
		return err
	}
	if merged != nil {
		w.log.Info("change request merged before it could be withdrawn", zap.Int64("pr_id", merged.ID))
		return w.enterMerged(ctx, *merged, review(w).foreignApproval(*merged))
	}
	return w.enter(ctx, status, nil, audit.Value("decidedBy", decider))
}

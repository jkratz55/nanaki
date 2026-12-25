package gitops

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

const (
	// After this many conflicts in a row something is wrong that trying again cannot solve.
	maxConflicts = 3
	// The Git host needs a moment to work out what a change means for a pull request.
	outOfDatePause = time.Second
)

// review handles a change request with an open pull request.
type review struct{ *task }

// run merges the pull request if nothing is against it (SPEC §13.6.5, "pr_open" and
// "awaiting_approval").
func (r review) run(ctx context.Context) (time.Duration, error) {
	pull, err := r.findPullRequest(ctx)
	if err != nil {
		return 0, err
	}
	if r.change.CommitSha == nil && (pull == nil || pull.State != PullRequestMerged) {
		return 0, r.reopen(ctx, "An earlier attempt to replace the pull request was interrupted.")
	}
	if pull == nil || pull.State == PullRequestDeclined {
		return 0, r.decline(ctx, pull)
	}
	if pull.State == PullRequestMerged {
		if err := r.enterMerged(ctx, *pull, r.foreignApproval(*pull)); err != nil {
			return 0, err
		}
		r.cleanUp(ctx)
		return 0, nil
	}
	if pull.Head != *r.change.CommitSha {
		return 0, r.reopen(ctx, "The branch was changed outside Nanaki.")
	}
	if err := r.checkName(); err != nil {
		return 0, r.giveUp(ctx, err)
	}
	approval := Approval{Approved: true}
	if Status(r.change.Status) == StatusAwaitingApproval {
		mayApprove, err := r.approvers(ctx, *pull)
		if err != nil {
			return 0, err
		}
		approval = Approved(r.change, *pull, mayApprove)
	}
	if !approval.Approved {
		return r.wait(ctx, approval.Reason)
	}
	return r.merge(ctx, *pull, approval)
}

// giveUp withdraws the pull request because of a reason, which is the result unless somebody
// has merged it in the meantime.
func (r review) giveUp(ctx context.Context, reason error) error {
	merged, err := r.withdraw(ctx, reason.Error())
	if err != nil {
		return err
	}
	if merged != nil {
		return r.enterMerged(ctx, *merged, r.foreignApproval(*merged))
	}
	return reason
}

// decline closes a change request whose pull request somebody has declined or deleted.
func (r review) decline(ctx context.Context, pull *PullRequest) error {
	reason := failure{"pull_request_declined", "The pull request was declined on the Git host."}
	if pull == nil {
		reason = failure{"pull_request_deleted", "The pull request was deleted on the Git host."}
	}
	err := r.enter(ctx, StatusDeclined, func(next *dbgen.ChangeRequest) { next.Error = new(reason.Error()) },
		audit.Value("reason", reason.message))
	if err == nil {
		r.cleanUp(ctx)
	}
	return err
}

// foreignApproval describes whose approval somebody relied on who has merged on the Git
// host. Nobody has to have approved.
func (r review) foreignApproval(pull PullRequest) Approval {
	if Status(r.change.Status) != StatusAwaitingApproval || r.change.ApprovedAt != nil {
		return Approval{}
	}
	approval := Approval{Source: approvedInBitbucket}
	if len(pull.Approvers) > 0 {
		approval.Approver = pull.Approvers[0].Slug
	}
	return approval
}

// approvers returns a function that says who may approve the change request.
func (r review) approvers(ctx context.Context, pull PullRequest) (func(email string) bool, error) {
	var emails []string
	for _, approver := range pull.Approvers {
		if approver.Email != "" {
			emails = append(emails, approver.Email)
		}
	}
	if len(emails) == 0 {
		return func(string) bool { return false }, nil
	}
	users, err := r.store.ListUsersByEmail(ctx, emails)
	if err != nil {
		return nil, err
	}
	resource := authz.Resource{}
	if r.instance.TeamID != nil {
		resource.TeamID = *r.instance.TeamID
	}
	if r.change.RequestedBy != nil {
		resource.RequesterID = *r.change.RequestedBy
	}
	return func(email string) bool {
		return slices.ContainsFunc(users, func(user dbgen.User) bool {
			identity := auth.Identity{UserID: user.ID, IsAdmin: user.IsAdmin}
			return strings.EqualFold(user.Email, email) && r.policy.Authorize(identity, authz.ChangeApprove, resource) == nil
		})
	}, nil
}

// wait notes what the pull request waits for, if there is something to say about it.
func (r review) wait(ctx context.Context, reason string) (time.Duration, error) {
	known := ""
	if r.change.MergeBlockedReason != nil {
		known = *r.change.MergeBlockedReason
	}
	if reason == known {
		return r.settings.PollInterval, nil
	}
	return r.settings.PollInterval, r.save(ctx, func(next *dbgen.ChangeRequest) {
		next.MergeBlockedReason = nil
		if reason != "" {
			next.MergeBlockedReason = &reason
		}
	})
}

// merge merges a pull request that is approved, unless the Git host objects.
func (r review) merge(ctx context.Context, pull PullRequest, approval Approval) (time.Duration, error) {
	state, err := r.pulls.Mergeability(ctx, pull.ID)
	if err != nil {
		return 0, err
	}
	if state.Conflicted {
		return 0, r.reopen(ctx, "This conflicts with what was merged in the meantime.")
	}
	if !state.Mergeable {
		reason := "the Git host does not allow the merge"
		if len(state.Vetoes) > 0 {
			reason = strings.Join(state.Vetoes, "; ")
		}
		if err := r.store.RecordVeto(ctx, &reason); err != nil {
			return 0, err
		}
		return r.wait(ctx, reason)
	}
	// Somebody may have cancelled it while this was going on.
	isWanted, err := r.store.MayStillMerge(ctx, dbgen.MayStillMergeParams{
		ID: r.change.ID, Status: r.change.Status, LockedBy: r.settings.ReplicaID,
	})
	if err != nil || !isWanted {
		return 0, err
	}
	merged, err := r.pulls.Merge(ctx, pull.ID, pull.Version, r.description().commitMessage())
	if errors.Is(err, ErrOutOfDate) {
		return outOfDatePause, nil // Look at it again. There may be an objection now.
	}
	if err != nil {
		return 0, err
	}
	if err := r.enterMerged(ctx, merged, approval); err != nil {
		return 0, err
	}
	r.cleanUp(ctx)
	r.creditApprover(ctx, pull.ID)
	return 0, nil
}

// creditApprover tells people who read the pull request who approved it in the Portal.
func (r review) creditApprover(ctx context.Context, id int64) {
	if r.change.ApprovedBy == nil {
		return
	}
	email, err := r.store.GetUserEmail(ctx, *r.change.ApprovedBy)
	if err == nil {
		err = r.pulls.Comment(ctx, id, "Approved in Nanaki by "+inline(email))
	}
	if err != nil {
		r.log.Warn("pull request not commented", zap.Error(err))
	}
}

// reopen gives up the pull request. The next attempt starts from the current state of the
// repository. An approval given in the Portal is still good then, because it is about the
// change and not about the pull request.
//
// That Nanaki does this itself is noted first, by forgetting the commit. If something goes
// wrong half-way, run would otherwise find a declined pull request, and take it for a decision
// of somebody on the Git host.
func (r review) reopen(ctx context.Context, reason string) error {
	if r.change.CommitSha != nil {
		if err := r.save(ctx, func(next *dbgen.ChangeRequest) { next.CommitSha = nil }); err != nil {
			return err
		}
	}
	number := r.change.PRID
	merged, err := r.withdraw(ctx, reason)
	if err != nil {
		return err
	}
	if merged != nil {
		return r.enterMerged(ctx, *merged, r.foreignApproval(*merged))
	}
	if r.change.Conflicts+1 >= maxConflicts {
		return failure{"merge_conflict", "The pull request could not be merged, even after several attempts. " + reason}
	}
	return r.enterAs(ctx, StatusPending, "change_request.reopened", func(next *dbgen.ChangeRequest) {
		next.Conflicts++
		next.Branch, next.BaseCommit, next.CommitSha, next.RenderInputs, next.MergeBlockedReason = nil, nil, nil, nil, nil
		next.PRID, next.PRURL, next.PRVersion = nil, nil, nil
	}, audit.Value("pullRequest", *number), audit.Value("reason", reason))
}

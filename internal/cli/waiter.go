package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

const (
	defaultWaitTimeout = 20 * time.Minute

	// operationWaitSeconds is how long the Portal holds back its answer about an operation
	// that goes on. Progress is seen this much later at worst.
	operationWaitSeconds = 5
)

type (
	changeAnswer    = portal.Answer[apiclient.ChangeRequest]
	operationAnswer = portal.Answer[apiclient.Operation]
)

// waitFlags are the flags of commands that can wait for the end of what they begin.
type waitFlags struct {
	wait    bool
	timeout time.Duration
}

func (f *waitFlags) add(command *cobra.Command, what string) {
	command.Flags().BoolVar(&f.wait, "wait", false, "wait until "+what)
	f.addTimeout(command)
}

// addTimeout is for commands that always wait.
func (f *waitFlags) addTimeout(command *cobra.Command) {
	command.Flags().DurationVar(&f.timeout, "timeout", defaultWaitTimeout, "how long to wait")
}

// waiter follows changes and operations until they end, and tells the user about every step.
type waiter struct {
	app     *app
	client  *portal.Client
	timeout time.Duration
	last    string // what the user was told last
}

func newWaiter(a *app, client *portal.Client, flags waitFlags) *waiter {
	return &waiter{app: a, client: client, timeout: flags.timeout}
}

// untilReady waits until a change has arrived and the instance is ready.
func (w *waiter) untilReady(ctx context.Context, change apiclient.ChangeRequest) (instanceAnswer, error) {
	advice := fmt.Sprintf("nanaki instance get %s", change.Instance.ID)
	return within(ctx, w.timeout, advice, func(ctx context.Context) (instanceAnswer, error) {
		if _, err := w.followChange(ctx, change.ID); err != nil {
			return instanceAnswer{}, err
		}
		settle := time.Duration(0)
		if change.Type == apiclient.ChangeRequestTypeUpdate && change.Instance.Engine == apiclient.EngineDragonfly {
			settle = w.app.settle
		}
		return w.followInstance(ctx, change.Instance.ID, settle)
	})
}

// untilApplied waits until a change has arrived. When an instance is deleted, that is the end.
func (w *waiter) untilApplied(ctx context.Context, id apiclient.ID) (changeAnswer, error) {
	return within(ctx, w.timeout, fmt.Sprintf("nanaki change get %s", id), func(ctx context.Context) (changeAnswer, error) {
		return w.followChange(ctx, id)
	})
}

// untilFinished waits until an operation has ended. It returns the operation also if that has
// failed.
func (w *waiter) untilFinished(ctx context.Context, id apiclient.ID) (operationAnswer, error) {
	return within(ctx, w.timeout, fmt.Sprintf("nanaki operation get %s", id), func(ctx context.Context) (operationAnswer, error) {
		return w.followOperation(ctx, id)
	})
}

func (w *waiter) followChange(ctx context.Context, id apiclient.ID) (changeAnswer, error) {
	for {
		change, err := patiently(ctx, w, func() (changeAnswer, error) {
			return portal.Read[apiclient.ChangeRequest](w.client.GetChangeRequest(ctx, id))
		})
		if err != nil {
			return change, err
		}
		w.tell(describeStep(change.Value))
		switch change.Value.Status {
		case apiclient.ChangeRequestStatusApplied:
			return change, nil
		case apiclient.ChangeRequestStatusDeclined, apiclient.ChangeRequestStatusCancelled,
			apiclient.ChangeRequestStatusFailed, apiclient.ChangeRequestStatusSuperseded:
			return change, &failedError{reason: fmt.Sprintf("the change request %s was not applied: it is %s", id, change.Value.Status)}
		}
		if err := pause(ctx, w.app.poll); err != nil {
			return change, err
		}
	}
}

// followInstance waits until an instance has been ready for a while.
func (w *waiter) followInstance(ctx context.Context, id apiclient.ID, settle time.Duration) (instanceAnswer, error) {
	began := time.Now()
	for {
		instance, err := patiently(ctx, w, func() (instanceAnswer, error) {
			return portal.Read[apiclient.InstanceDetail](w.client.GetInstance(ctx, id))
		})
		if err != nil {
			return instance, err
		}
		isReady := instance.Value.Status == apiclient.InstanceStatusReady
		switch {
		case isReady && time.Since(began) >= settle:
			w.tell("The instance is ready.")
			return instance, nil
		case isReady:
			w.tell("Waiting for the operator to notice the change")
		default:
			began, settle = time.Now(), 0 // It has begun, so ready will mean ready.
			w.tell(withDetail("The instance is "+string(instance.Value.Status), instance.Value.StatusMessage))
		}
		if err := pause(ctx, w.app.poll); err != nil {
			return instance, err
		}
	}
}

func (w *waiter) followOperation(ctx context.Context, id apiclient.ID) (operationAnswer, error) {
	seconds, told := operationWaitSeconds, 0
	for {
		asked := time.Now()
		operation, err := patiently(ctx, w, func() (operationAnswer, error) {
			return portal.Read[apiclient.Operation](w.client.GetOperation(ctx, id, &apiclient.GetOperationParams{Wait: &seconds}))
		})
		if err != nil {
			return operation, err
		}
		progress := operation.Value.Progress
		for _, step := range progress[min(told, len(progress)):] {
			w.tell(step.Message)
		}
		told = len(progress)
		if isFinished(operation.Value.Status) {
			return operation, operationError(operation.Value)
		}
		// The Portal has held back its answer already, unless something keeps it from that.
		if time.Since(asked) < w.app.poll {
			if err := pause(ctx, w.app.poll); err != nil {
				return operation, err
			}
		}
	}
}

// tell writes a line unless it is the same as before.
func (w *waiter) tell(line string) {
	if line != w.last {
		w.app.note("%s  %s", time.Now().Format(time.TimeOnly), line)
		w.last = line
	}
}

// describeStep says how far a change has come. Whoever waits for an approval needs to know
// where it can be given.
func describeStep(change apiclient.ChangeRequest) string {
	pullRequest := ""
	if change.PullRequest != nil {
		pullRequest = change.PullRequest.URL
	}
	switch change.Status {
	case apiclient.ChangeRequestStatusPending:
		return "Waiting for a pull request"
	case apiclient.ChangeRequestStatusPrOpen:
		return withDetail(withDetail("Pull request open", pullRequest), orEmpty(change.MergeBlockedReason))
	case apiclient.ChangeRequestStatusAwaitingApproval:
		if change.Approval != nil {
			return withDetail("Approved by "+change.Approval.By, orEmpty(change.MergeBlockedReason))
		}
		return withDetail("Waiting for approval by Platform Engineering", pullRequest)
	case apiclient.ChangeRequestStatusMerged:
		if change.ApplyDelayed {
			return "Merged a while ago, but the cluster still has not got it"
		}
		return "Merged, waiting for the cluster"
	case apiclient.ChangeRequestStatusApplied:
		return "Applied"
	default:
		return withDetail("The change request is "+string(change.Status), orEmpty(change.Error))
	}
}

func isFinished(status apiclient.OperationStatus) bool {
	return status == apiclient.OperationStatusSucceeded || status == apiclient.OperationStatusFailed ||
		status == apiclient.OperationStatusTimedOut
}

// operationError returns why an operation has not succeeded, or nil.
func operationError(operation apiclient.Operation) error {
	switch operation.Status {
	case apiclient.OperationStatusFailed:
		return &failedError{reason: withDetail(string(operation.Kind)+" failed", orEmpty(operation.ErrorMessage))}
	case apiclient.OperationStatusTimedOut:
		return &failedError{reason: withDetail(string(operation.Kind)+" took too long", orEmpty(operation.ErrorMessage))}
	default:
		return nil
	}
}

func withDetail(text, detail string) string {
	if detail == "" {
		return text
	}
	return text + ": " + detail
}

func orEmpty(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// within limits how long something takes, and says how to go on if that was not enough.
func within[T any](ctx context.Context, limit time.Duration, advice string, do func(ctx context.Context) (T, error)) (T, error) {
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	result, err := do(limited)
	if err != nil && limited.Err() != nil && ctx.Err() == nil {
		return result, &tooLateError{advice: advice}
	}
	return result, err
}

// patiently tries again as long as the Portal cannot be reached: it may be restarted while
// somebody waits.
func patiently[T any](ctx context.Context, w *waiter, ask func() (T, error)) (T, error) {
	for {
		answer, err := ask()
		if err == nil || ctx.Err() != nil || !portal.IsTransient(err) {
			return answer, err
		}
		w.tell("The Portal does not answer, trying again: " + output.Clean(err.Error()))
		if err := pause(ctx, w.app.poll); err != nil {
			return answer, err
		}
	}
}

func pause(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

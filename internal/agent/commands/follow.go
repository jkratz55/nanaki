package commands

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
)

// errTimeUp means that a command had to end before what it was waiting for.
var errTimeUp = errors.New("the time is up")

// follow watches something that goes on in the cluster until it is done, and reports every
// change. If observe returns a failure, there is nothing left to wait for. It also returns
// what was reported last.
func follow(
	ctx context.Context, work work, interval time.Duration, observe func(ctx context.Context) (progress string, isDone bool, err error),
) (last string, err error) {
	for {
		progress, isDone, err := observe(ctx)
		known, isFinal := errors.AsType[*failure](err)
		switch {
		case isFinal:
			return last, known
		case err != nil && ctx.Err() == nil:
			// It goes on, whether the API server answers or not.
			work.logger.Warn("cannot see how it is going", zap.Error(err))
		case err == nil && progress != last:
			last = progress
			work.report(last)
		}
		if err == nil && isDone {
			return last, nil
		}
		select {
		case <-ctx.Done():
			return last, errTimeUp
		case <-time.After(interval):
		}
	}
}

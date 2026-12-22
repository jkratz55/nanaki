package gitops

import (
	"context"
	"time"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// arrivalPause is only for when a message from an Agent was missed.
const arrivalPause = 10 * time.Second

// arrival handles a change request that is merged.
type arrival struct{ *task }

// run closes the change request if it has arrived in the cluster (SPEC §13.6.5, "merged").
func (a arrival) run(ctx context.Context) (time.Duration, error) {
	arrived, err := a.hasArrived(ctx)
	if err != nil || !arrived {
		return arrivalPause, err
	}
	return 0, a.enter(ctx, StatusApplied, nil)
}

func (a arrival) hasArrived(ctx context.Context) (bool, error) {
	if a.change.Type == instances.TypeDelete {
		return !a.instance.GitPresent && a.instance.Observed == nil, nil
	}
	if a.instance.ObservedChangeID == nil {
		return false, nil
	}
	isCurrent, err := a.store.IsMergedLater(ctx, dbgen.IsMergedLaterParams{ID: a.change.ID, Later: *a.instance.ObservedChangeID})
	if err != nil || !isCurrent {
		return false, err
	}
	observed, err := instances.DecodeObserved(a.instance.Observed)
	if err != nil {
		return false, err
	}
	// Only Nanaki's own Controller says which generation it has dealt with.
	return a.instance.ResourceKind != instances.KindRedisInstance || observed.GetObservedGeneration() == observed.GetGeneration(), nil
}

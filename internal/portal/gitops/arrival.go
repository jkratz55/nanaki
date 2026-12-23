package gitops

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// arrivalPause is only for when a message from an Agent was missed.
const arrivalPause = 10 * time.Second

// sourceGit is the source of change requests that the indexer has found.
const sourceGit = "git"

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
	// Something merged later is there already, so this will not come any more.
	isOvertaken, err := a.store.HasLaterApplied(ctx, a.change.ID)
	if err != nil || isOvertaken {
		return isOvertaken, err
	}
	observed, err := instances.DecodeObserved(a.instance.Observed)
	if err != nil || observed == nil {
		return false, err
	}
	isCurrent, err := a.isDeployed(ctx, observed)
	if err != nil || !isCurrent {
		return false, err
	}
	// Only Nanaki's own Controller says which generation it has dealt with.
	return a.instance.ResourceKind != instances.KindRedisInstance || observed.GetObservedGeneration() == observed.GetGeneration(), nil
}

// isDeployed reports whether the resource in the cluster is what the change request has
// made of it, or something later.
func (a arrival) isDeployed(ctx context.Context, observed *agentpb.Instance) (bool, error) {
	if a.change.Source == sourceGit {
		// People who edit a file leave the ID of the last change request in it.
		var spec instancespec.InstanceSpec
		err := json.Unmarshal([]byte(observed.GetAnnotations()[naming.AnnotationSpec]), &spec)
		return err == nil && len(instances.Compare(a.change.SpecAfter, &spec)) == 0, nil
	}
	if a.instance.ObservedChangeID == nil {
		return false, nil
	}
	return a.store.IsMergedLater(ctx, dbgen.IsMergedLaterParams{ID: a.change.ID, Later: *a.instance.ObservedChangeID})
}

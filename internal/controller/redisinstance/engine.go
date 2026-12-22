package redisinstance

import (
	"context"

	"github.com/jkratz55/nanaki/internal/engine/sentinel"
)

// engine talks to the Redis servers and Sentinels of an instance. Tests replace
// it, because their API server has no pods that could answer.
type engine interface {
	Observe(ctx context.Context, cluster sentinel.Cluster) sentinel.View
	Failover(ctx context.Context, cluster sentinel.Cluster, oldMaster sentinel.Member, limits sentinel.FailoverLimits) error
	PreventPromotion(ctx context.Context, cluster sentinel.Cluster, members []sentinel.Member) (known bool, err error)
	ResetStaleMembership(ctx context.Context, cluster sentinel.Cluster) (busy bool, err error)
}

// sentinelEngine is the engine that connects to the pods.
type sentinelEngine struct{}

func (sentinelEngine) Observe(ctx context.Context, cluster sentinel.Cluster) sentinel.View {
	return sentinel.Observe(ctx, cluster)
}

func (sentinelEngine) Failover(
	ctx context.Context, cluster sentinel.Cluster, oldMaster sentinel.Member, limits sentinel.FailoverLimits,
) error {
	return sentinel.CoordinatedFailover(ctx, cluster, oldMaster, limits)
}

func (sentinelEngine) PreventPromotion(ctx context.Context, cluster sentinel.Cluster, members []sentinel.Member) (known bool, err error) {
	return sentinel.PreventPromotion(ctx, cluster, members)
}

func (sentinelEngine) ResetStaleMembership(ctx context.Context, cluster sentinel.Cluster) (busy bool, err error) {
	return sentinel.ResetStaleMembership(ctx, cluster)
}

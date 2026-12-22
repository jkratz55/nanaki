package inventory

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/logging"
)

const roleInterval = 10 * time.Second

// accessResolver finds out how to connect to an instance.
type accessResolver interface {
	Resolve(ctx context.Context, instance *agentpb.Instance) (access.Access, error)
}

// RoleWatcher asks the pods of redis-ha releases which one is the master. For other
// instances the Controller or the Dragonfly operator says so.
type RoleWatcher struct {
	inventory *Inventory
	resolver  accessResolver
	ask       func(ctx context.Context, access access.Access, timeout time.Duration) access.Roles
	limits    config.SamplerConfig
	problems  map[instanceKey]string // why releases could not be asked, as last logged
	logger    *zap.Logger
}

// NewRoleWatcher returns a RoleWatcher that tells the Inventory what it finds out.
func NewRoleWatcher(inventory *Inventory, resolver *access.Resolver, limits config.SamplerConfig, logger *zap.Logger) *RoleWatcher {
	return &RoleWatcher{
		inventory: inventory, resolver: resolver, ask: access.AskRoles, limits: limits, problems: map[instanceKey]string{},
		logger: logger.Named("roles"),
	}
}

// Run asks regularly until the context is over.
func (w *RoleWatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(roleInterval)
	defer ticker.Stop()
	for {
		w.askAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *RoleWatcher) askAll(ctx context.Context) {
	var releases []*agentpb.Instance
	for _, instance := range w.inventory.Instances() {
		if instance.GetRef().GetKind() == agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE {
			releases = append(releases, instance)
		}
	}
	errs := make([]error, len(releases))
	slots := make(chan struct{}, w.limits.Concurrency)
	var group sync.WaitGroup
	for i, release := range releases {
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			target, err := w.resolver.Resolve(ctx, release)
			var roles access.Roles
			if err == nil {
				roles = w.ask(ctx, target, w.limits.PodTimeout)
			}
			if ctx.Err() == nil {
				w.inventory.setRoles(release.GetRef(), roles)
				errs[i] = err
			}
		})
	}
	group.Wait()
	w.report(releases, errs)
}

// report logs why releases could not be asked, but not the same reason over and over.
func (w *RoleWatcher) report(releases []*agentpb.Instance, errs []error) {
	problems := map[instanceKey]string{}
	for i, release := range releases {
		if errs[i] == nil {
			continue
		}
		ref := release.GetRef()
		problems[keyOf(ref)] = errs[i].Error()
		if w.problems[keyOf(ref)] != errs[i].Error() {
			w.logger.Warn("cannot connect to an instance", logging.Instance(ref.GetNamespace(), ref.GetName()), zap.Error(errs[i]))
		}
	}
	w.problems = problems
}

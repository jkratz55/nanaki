package inventory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/logging"
)

const (
	// settleTime is how long to wait after a change, because most come in groups.
	settleTime = time.Second
	// refreshInterval is how often to look without a change. The phase of some
	// instances depends on the time, and a Secret can change unnoticed.
	refreshInterval = 5 * time.Minute
)

// instanceKey identifies an instance as people do.
type instanceKey struct {
	kind            agentpb.ResourceKind
	namespace, name string
}

func keyOf(ref *agentpb.InstanceRef) instanceKey {
	return instanceKey{kind: ref.GetKind(), namespace: ref.GetNamespace(), name: ref.GetName()}
}

func (k instanceKey) compare(other instanceKey) int {
	return cmp.Or(cmp.Compare(k.namespace, other.namespace), cmp.Compare(k.name, other.name), cmp.Compare(k.kind, other.kind))
}

// Outbox takes news about instances to the Portal.
type Outbox interface {
	AddUpdate(instance *agentpb.Instance)
	AddRemoval(ref *agentpb.InstanceRef, at time.Time)
}

// objectReader returns copies of what is in the cluster.
type objectReader interface {
	read(ctx context.Context) (*objects, error)
}

// Dependencies is what an Inventory works with.
type Dependencies struct {
	Kubernetes   *rest.Config
	Capabilities Capabilities
	Outbox       Outbox
	Metrics      prometheus.Registerer
	Logger       *zap.Logger
}

// Inventory knows the instances in the cluster and tells the Outbox about every change.
type Inventory struct {
	settings config.Config
	cache    *clusterCache
	source   objectReader // the cache, except in tests
	details  *detailReader
	reloader *certificateReloader // nil in tests
	outbox   Outbox
	counts   *prometheus.GaugeVec
	logger   *zap.Logger

	wake      chan struct{} // holds one entry if something has changed
	refreshed chan struct{} // holds one entry if the instances have been looked at since
	synced    chan struct{} // closed when the instances are known

	// settled has the UIDs of the instances that have been ready. Only refresh uses it.
	settled map[instanceKey]string

	mu        sync.Mutex
	instances map[instanceKey]*agentpb.Instance // no message is ever changed
	roles     map[instanceKey]access.Roles
}

// New returns an Inventory that knows nothing until Run is called.
func New(settings config.Config, dependencies Dependencies) (*Inventory, error) {
	live, err := client.New(dependencies.Kubernetes, client.Options{Scheme: NewScheme()})
	if err != nil {
		return nil, err
	}
	i := newInventory(settings, live, dependencies)
	if i.cache, err = newClusterCache(dependencies.Kubernetes, settings, dependencies.Capabilities, i.changed); err != nil {
		return nil, err
	}
	i.source = i.cache
	i.reloader = newCertificateReloader(i.source, live, i.refreshed, i.logger)
	return i, nil
}

func newInventory(settings config.Config, live client.Reader, dependencies Dependencies) *Inventory {
	logger := dependencies.Logger.Named("inventory")
	return &Inventory{
		settings: settings, details: newDetailReader(live, logger), outbox: dependencies.Outbox,
		counts: newInstanceCounts(dependencies.Metrics), logger: logger,
		wake: make(chan struct{}, 1), refreshed: make(chan struct{}, 1), synced: make(chan struct{}),
		instances: map[instanceKey]*agentpb.Instance{}, roles: map[instanceKey]access.Roles{}, settled: map[instanceKey]string{},
	}
}

// Cached returns a reader for the objects that the Inventory watches. It fails for all
// others. It must not be used before Synced.
func (i *Inventory) Cached() client.Reader { return i.cache.main }

// Synced is closed when all instances are known. Whoever asks for them earlier would take
// the cluster for empty.
func (i *Inventory) Synced() <-chan struct{} { return i.synced }

// Instances returns all instances, in no particular order. They must not be changed.
func (i *Inventory) Instances() []*agentpb.Instance {
	i.mu.Lock()
	defer i.mu.Unlock()
	all := make([]*agentpb.Instance, 0, len(i.instances))
	for _, instance := range i.instances {
		all = append(all, instance)
	}
	return all
}

// Run watches the cluster until the context is over.
func (i *Inventory) Run(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	watching := make(chan error, 1)
	go func() {
		defer stop()
		watching <- i.cache.run(ctx)
	}()
	err := i.cache.subscribe(ctx)
	if ctx.Err() == nil && err == nil {
		// Pods that do not answer must not keep the Portal from hearing about others.
		var reloading sync.WaitGroup
		reloading.Go(func() { i.reloader.run(ctx) })
		i.follow(ctx)
		reloading.Wait()
	}
	if ctx.Err() != nil {
		err = nil // It was interrupted. If the watching has failed, its error says why.
	}
	stop()
	if failure := <-watching; failure != nil {
		return fmt.Errorf("watch the cluster: %w", failure)
	}
	return err
}

// follow looks at the cluster now and then after every change.
func (i *Inventory) follow(ctx context.Context) {
	i.refresh(ctx)
	close(i.synced)
	i.logger.Info("the instances are known", zap.Int("instances", len(i.Instances())))
	regularly := time.NewTicker(refreshInterval)
	defer regularly.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-regularly.C:
		case <-i.wake:
			select {
			case <-ctx.Done():
				return
			case <-time.After(settleTime):
			}
			select { // What has changed since is about to be seen too.
			case <-i.wake:
			default:
			}
		}
		i.refresh(ctx)
	}
}

// changed says that it is time to look again. It never waits.
func (i *Inventory) changed() { announce(i.wake) }

// announce puts an entry into a channel that has room for one.
func announce(channel chan<- struct{}) {
	select {
	case channel <- struct{}{}:
	default: // Already announced.
	}
}

// SetRoles records what the pods of a redis-ha release say about themselves. For other
// instances the Controller or the Dragonfly operator knows it.
func (i *Inventory) SetRoles(ref *agentpb.InstanceRef, roles access.Roles) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.roles[keyOf(ref)].Equal(roles) {
		return
	}
	i.roles[keyOf(ref)] = roles
	i.changed()
}

// refresh describes all instances anew and reports the differences.
func (i *Inventory) refresh(ctx context.Context) {
	found, err := i.source.read(ctx)
	if err != nil {
		i.logger.Error("cannot read the caches", zap.Error(err))
		return
	}
	i.mu.Lock()
	previous := i.instances
	roles := make(map[instanceKey]access.Roles, len(i.roles))
	for key, known := range i.roles {
		roles[key] = known
	}
	i.mu.Unlock()

	now := time.Now()
	details := i.details.at(ctx, found, now)
	current := i.build(surroundings{
		objects: found, details: details, roles: roles, settled: i.settled, clusterDomain: i.settings.ClusterDomain, now: now,
	}, previous)
	details.finish()
	if ctx.Err() != nil {
		return // Details may be missing.
	}
	i.replace(previous, current, now)
	announce(i.refreshed)
}

// build describes the instances that there are.
func (i *Inventory) build(around surroundings, previous map[instanceKey]*agentpb.Instance) map[instanceKey]*agentpb.Instance {
	current := map[instanceKey]*agentpb.Instance{}
	add := func(instance *agentpb.Instance) { current[keyOf(instance.GetRef())] = instance }
	for n := range around.redisInstances {
		add(buildRedisInstance(&around.redisInstances[n], around))
	}
	for _, dragonfly := range around.dragonflies {
		add(buildDragonfly(dragonfly, around))
	}
	dragonflyKey := func(name types.NamespacedName) instanceKey {
		return instanceKey{kind: agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, namespace: name.Namespace, name: name.Name}
	}
	for name, err := range around.unreadable {
		i.logger.Error("cannot understand a Dragonfly resource", logging.Instance(name.Namespace, name.Name), zap.Error(err))
		if last := previous[dragonflyKey(name)]; last != nil {
			add(last)
		}
	}
	if i.settings.Discovery.Dragonfly {
		for name, credential := range around.credentials {
			key := dragonflyKey(name)
			if current[key] == nil && isCleaningUp(credential) {
				add(buildVanishedDragonfly(credential, previous[key]))
			}
		}
	}
	if i.settings.Discovery.RedisHA.Enabled {
		for _, statefulSet := range around.statefulSets {
			if isRelease(statefulSet, i.settings.Discovery.RedisHA.AppLabelValues) {
				add(buildRedisHARelease(statefulSet, around))
			}
		}
	}
	return current
}

// replace makes current the known instances and reports what is different from before.
// An instance is known here before the Outbox hears of it, because a snapshot may be sent
// at any time.
func (i *Inventory) replace(previous, current map[instanceKey]*agentpb.Instance, now time.Time) {
	var updated []*agentpb.Instance
	var removed []*agentpb.InstanceRef
	for key, instance := range current {
		last := previous[key]
		instance.ObservedAt = last.GetObservedAt()
		if last != nil && proto.Equal(instance, last) {
			current[key] = last
			continue
		}
		instance.ObservedAt = timestamppb.New(now)
		updated = append(updated, instance)
	}
	for key, last := range previous {
		// Another object of the same name is another instance.
		if instance := current[key]; instance == nil || instance.GetRef().GetUid() != last.GetRef().GetUid() {
			removed = append(removed, last.GetRef())
		}
	}
	i.mu.Lock()
	i.instances = current
	for key := range i.roles {
		if current[key] == nil {
			delete(i.roles, key)
		}
	}
	i.mu.Unlock()
	i.count(current)
	i.settle(current)

	for _, ref := range removed {
		i.logger.Info("instance removed", logging.Instance(ref.GetNamespace(), ref.GetName()), zap.Stringer("kind", ref.GetKind()))
		i.outbox.AddRemoval(ref, now)
	}
	slices.SortFunc(updated, func(a, b *agentpb.Instance) int { return keyOf(a.GetRef()).compare(keyOf(b.GetRef())) })
	for _, instance := range updated {
		ref := instance.GetRef()
		i.logger.Debug("instance changed", logging.Instance(ref.GetNamespace(), ref.GetName()),
			zap.Stringer("kind", ref.GetKind()), zap.Stringer("phase", instance.GetPhase()))
		i.outbox.AddUpdate(instance)
	}
}

// settle remembers which instances have been ready.
func (i *Inventory) settle(instances map[instanceKey]*agentpb.Instance) {
	settled := map[instanceKey]string{}
	for key, instance := range instances {
		uid := instance.GetRef().GetUid()
		if instance.GetPhase() == agentpb.Phase_PHASE_READY || i.settled[key] == uid {
			settled[key] = uid
		}
	}
	i.settled = settled
}

// count updates the metric.
func (i *Inventory) count(instances map[instanceKey]*agentpb.Instance) {
	numbers := map[agentpb.ResourceKind]int{}
	for key := range instances {
		numbers[key.kind]++
	}
	for kind, name := range kindNames {
		i.counts.WithLabelValues(name).Set(float64(numbers[kind]))
	}
}

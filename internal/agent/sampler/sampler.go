package sampler

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/logging"
)

const (
	// defaultInterval applies until the Portal has said how often it wants samples.
	defaultInterval = 30 * time.Second
	// batchSize is the most samples that fit in one message (SPEC §12.3).
	batchSize = 200
)

// Inventory knows the instances in the cluster.
type Inventory interface {
	Instances() []*agentpb.Instance
	// SetRoles is told what the pods of a redis-ha release say about themselves.
	SetRoles(ref *agentpb.InstanceRef, roles access.Roles)
}

// Outbox takes samples to the Portal.
type Outbox interface {
	AddMetrics(batch *agentpb.MetricsBatch)
}

// Resolver finds out how to connect to an instance.
type Resolver interface {
	Resolve(ctx context.Context, instance *agentpb.Instance) (access.Access, error)
}

// Dependencies is what a Sampler works with.
type Dependencies struct {
	Inventory Inventory
	Outbox    Outbox
	Resolver  Resolver
	Metrics   prometheus.Registerer
	Logger    *zap.Logger
}

// instanceKey identifies an instance as people do.
type instanceKey struct {
	kind            agentpb.ResourceKind
	namespace, name string
}

func keyOf(ref *agentpb.InstanceRef) instanceKey {
	return instanceKey{kind: ref.GetKind(), namespace: ref.GetNamespace(), name: ref.GetName()}
}

// Sampler measures all instances at regular intervals.
type Sampler struct {
	limits    config.SamplerConfig
	inventory Inventory
	outbox    Outbox
	resolver  Resolver
	readInfo  func(ctx context.Context, target access.Access, pod access.PodTarget, timeout time.Duration) (redisconn.Info, error)
	askRoles  func(ctx context.Context, target access.Access, timeout time.Duration) access.Roles
	metrics   metrics
	logger    *zap.Logger

	intervals chan time.Duration // holds the latest one that Run has not seen yet

	// Only Run uses these.
	interval  time.Duration
	histories map[instanceKey]history
	problems  map[instanceKey]string // why instances could not be sampled, as last logged
}

// New returns a Sampler that does nothing until Run is called.
func New(limits config.SamplerConfig, dependencies Dependencies) *Sampler {
	return &Sampler{
		limits: limits, inventory: dependencies.Inventory, outbox: dependencies.Outbox, resolver: dependencies.Resolver,
		readInfo: readInfo, askRoles: access.AskRoles, metrics: newMetrics(dependencies.Metrics),
		logger: dependencies.Logger.Named("sampler"), intervals: make(chan time.Duration, 1), interval: defaultInterval,
		histories: map[instanceKey]history{}, problems: map[instanceKey]string{},
	}
}

// SetInterval changes how often there is a sample. It never waits. Only one goroutine may
// call it at a time.
func (s *Sampler) SetInterval(interval time.Duration) {
	select {
	case <-s.intervals: // It is out of date.
	default:
	}
	s.intervals <- interval
}

// Run samples until the context is over. It does so at whole multiples of the interval, for
// instance at every full and half minute. Each point of a chart then gets exactly one
// sample, however long a round takes.
func (s *Sampler) Run(ctx context.Context) {
	// The first round only finds out the roles, and what the counters start from. Samples
	// without rates would look as if nobody had used the instances.
	s.sampleAll(ctx, time.Now())
	next := s.after(time.Now())
	for {
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case interval := <-s.intervals:
			timer.Stop()
			if interval > 0 && interval != s.interval {
				s.logger.Info("sampling interval changed", zap.Duration("interval_seconds", interval))
				s.interval = interval
				next = s.after(time.Now())
			}
			continue
		case <-timer.C:
		}
		s.send(s.sampleAll(ctx, next))
		next = s.after(time.Now())
	}
}

// after returns the first time after t at which there should be samples.
func (s *Sampler) after(t time.Time) time.Time {
	return t.Truncate(s.interval).Add(s.interval)
}

func (s *Sampler) send(samples []*agentpb.MetricSample) {
	for batch := range slices.Chunk(samples, batchSize) {
		s.outbox.AddMetrics(&agentpb.MetricsBatch{Samples: batch})
	}
}

// result is what became of the attempt to sample an instance.
type result struct {
	sample  *agentpb.MetricSample
	history history
	err     error // why something is missing
}

// sampleAll samples every instance once. All samples get the same time. It returns none if
// it is interrupted.
func (s *Sampler) sampleAll(ctx context.Context, at time.Time) []*agentpb.MetricSample {
	instances := s.inventory.Instances()
	results := make([]result, len(instances))
	slots := make(chan struct{}, s.limits.Concurrency)
	var group sync.WaitGroup
	for i, instance := range instances {
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			started := time.Now()
			results[i] = s.sample(ctx, instance)
			s.metrics.duration.Observe(time.Since(started).Seconds())
		})
	}
	group.Wait()
	if ctx.Err() != nil {
		return nil
	}
	samples := make([]*agentpb.MetricSample, len(instances))
	// Whatever belongs to an instance that is gone is forgotten with the old maps.
	histories, problems := make(map[instanceKey]history, len(instances)), map[instanceKey]string{}
	for i, instance := range instances {
		ref, r := instance.GetRef(), results[i]
		key := keyOf(ref)
		histories[key] = r.history
		r.sample.Instance, r.sample.At = ref, timestamppb.New(at)
		samples[i] = r.sample
		if !r.sample.GetReachable() {
			s.metrics.failures.WithLabelValues(inventory.KindName(ref.GetKind())).Inc()
		}
		if r.err == nil {
			continue
		}
		problems[key] = r.err.Error()
		if s.problems[key] != problems[key] { // Do not repeat it in every round.
			s.logger.Warn("cannot sample an instance completely", logging.Instance(ref.GetNamespace(), ref.GetName()), zap.Error(r.err))
		}
	}
	s.histories, s.problems = histories, problems
	return samples
}

// sample asks the pods of one instance, all at the same time.
func (s *Sampler) sample(ctx context.Context, instance *agentpb.Instance) result {
	ref := instance.GetRef()
	previous := s.histories[keyOf(ref)]
	isRelease := ref.GetKind() == agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE
	target, err := s.resolver.Resolve(ctx, instance)
	if err != nil {
		if isRelease && ctx.Err() == nil {
			s.inventory.SetRoles(ref, access.Roles{})
		}
		return result{sample: previous.summarize(nil, nil), err: err}
	}
	known := knownMaster(target)
	var group sync.WaitGroup
	if isRelease {
		group.Go(func() {
			roles := s.askRoles(ctx, target, s.limits.PodTimeout)
			known = roles.Master
			if ctx.Err() == nil {
				s.inventory.SetRoles(ref, roles)
			}
		})
	}
	answers, errs := make([]answer, len(target.Pods)), make([]error, len(target.Pods))
	for i, pod := range target.Pods {
		group.Go(func() {
			info, err := s.readInfo(ctx, target, pod, s.limits.PodTimeout)
			if err != nil {
				errs[i] = fmt.Errorf("pod %s: %w", pod.Name, err)
				return
			}
			answers[i] = answer{pod: pod, info: info, count: count{at: time.Now(), counters: newCounters(info)}}
		})
	}
	group.Wait()
	answers = slices.DeleteFunc(answers, func(a answer) bool { return a.info == nil })
	master := findMaster(answers, known)
	return result{sample: previous.summarize(answers, master), history: newHistory(answers, master), err: errors.Join(errs...)}
}

// knownMaster returns the pod that the inventory takes for the master, or nil.
func knownMaster(target access.Access) *access.PodTarget {
	i := slices.IndexFunc(target.Pods, func(pod access.PodTarget) bool { return pod.Role == agentpb.Role_ROLE_MASTER })
	if i < 0 {
		return nil
	}
	return &target.Pods[i]
}

// readInfo connects to a pod and asks for INFO, all of which may take as long as timeout.
func readInfo(
	ctx context.Context, target access.Access, pod access.PodTarget, timeout time.Duration,
) (redisconn.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client, err := redisconn.Open(ctx, redisconn.Options{
		Address: net.JoinHostPort(pod.IP, strconv.Itoa(target.Port)), Passwords: target.Passwords(), Timeout: timeout,
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = client.Close() }() // Nothing is lost.
	return redisconn.ReadInfo(ctx, client)
}

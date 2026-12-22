package sampler

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

const (
	kindRedis     = agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE
	kindRelease   = agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE
	kindDragonfly = agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY
)

// fakeCluster is everything that a Sampler talks to. Each instance has a pod "<name>-0",
// which is the master, and a pod "<name>-1".
type fakeCluster struct {
	mu           sync.Mutex
	instances    []*agentpb.Instance
	unresolvable map[string]error // by name of the instance
	silent       map[string]error // by name of the pod
	delay        time.Duration    // until a pod answers
	busy, peak   int              // instances being asked, now and at most
	roles        map[string]access.Roles
	batches      []*agentpb.MetricsBatch
}

func (f *fakeCluster) Instances() []*agentpb.Instance {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.instances
}

func (f *fakeCluster) SetRoles(ref *agentpb.InstanceRef, roles access.Roles) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.roles[ref.GetName()] = roles
}

func (f *fakeCluster) AddMetrics(batch *agentpb.MetricsBatch) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batches = append(f.batches, batch)
}

func (f *fakeCluster) Resolve(_ context.Context, instance *agentpb.Instance) (access.Access, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.busy++
	f.peak = max(f.peak, f.busy)
	name := instance.GetRef().GetName()
	if err := f.unresolvable[name]; err != nil {
		f.busy--
		return access.Access{}, err
	}
	return access.Access{Kind: instance.GetRef().GetKind(), Pods: []access.PodTarget{{Name: name + "-0"}, {Name: name + "-1"}}}, nil
}

func (f *fakeCluster) readInfo(ctx context.Context, _ access.Access, pod access.PodTarget, _ time.Duration) (redisconn.Info, error) {
	select {
	case <-ctx.Done():
	case <-time.After(f.delay):
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	role := "slave"
	if pod.Name[len(pod.Name)-1] == '0' {
		role = "master"
		f.busy--
	}
	if err := f.silent[pod.Name]; err != nil {
		return nil, err
	}
	received := int(time.Since(testEpoch).Seconds()) * 60 // 60 per second
	return redisconn.ParseInfo(fmt.Sprintf("# Server\nrun_id:1\n# Stats\ntotal_net_input_bytes:%d\n# Replication\nrole:%s\n", received, role)), nil
}

// askRoles says that the first pod is the master.
func (f *fakeCluster) askRoles(_ context.Context, target access.Access, _ time.Duration) access.Roles {
	return access.Roles{Master: &target.Pods[0]}
}

// testEpoch is when time starts in a synctest bubble.
var testEpoch = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// samples returns the samples of all batches, and forgets them.
func (f *fakeCluster) samples() (all []*agentpb.MetricSample) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, batch := range f.batches {
		all = append(all, batch.GetSamples()...)
	}
	f.batches = nil
	return all
}

func newTestInstance(kind agentpb.ResourceKind, name string) *agentpb.Instance {
	return &agentpb.Instance{Ref: &agentpb.InstanceRef{Kind: kind, Namespace: "x", Name: name, Uid: "uid-" + name}}
}

func newTestSampler(instances ...*agentpb.Instance) (*Sampler, *fakeCluster, *observer.ObservedLogs) {
	cluster := &fakeCluster{instances: instances, unresolvable: map[string]error{}, silent: map[string]error{}, roles: map[string]access.Roles{}}
	core, logs := observer.New(zap.WarnLevel)
	s := New(config.SamplerConfig{Concurrency: 2, PodTimeout: time.Second}, Dependencies{
		Inventory: cluster, Outbox: cluster, Resolver: cluster, Metrics: prometheus.NewRegistry(), Logger: zap.New(core),
	})
	s.readInfo, s.askRoles = cluster.readInfo, cluster.askRoles
	return s, cluster, logs
}

// run runs a Sampler until the returned function is called.
func run(t *testing.T, s *Sampler) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var running sync.WaitGroup
	running.Go(func() { s.Run(ctx) })
	return func() {
		cancel()
		running.Wait()
	}
}

func TestSampler_Run(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(12 * time.Second)
		s, cluster, _ := newTestSampler(newTestInstance(kindRedis, "a"))
		cluster.delay = time.Second
		defer run(t, s)()
		times := func() (seconds []float64) {
			synctest.Wait()
			for _, sample := range cluster.samples() {
				assert.Equal(t, 2*60.0, sample.GetNetInputBytesPerSec(), "both pods together")
				assert.True(t, sample.GetReachable())
				assert.Equal(t, "uid-a", sample.GetInstance().GetUid())
				seconds = append(seconds, sample.GetAt().AsTime().Sub(testEpoch).Seconds())
			}
			return seconds
		}
		time.Sleep(10 * time.Second)
		assert.Empty(t, times(), "there is nothing to compare the first answers with")
		time.Sleep(100 * time.Second)
		assert.Equal(t, []float64{30, 60, 90, 120}, times())

		s.SetInterval(0)
		s.SetInterval(10 * time.Second) // It is 12:02:02.
		time.Sleep(20 * time.Second)
		assert.Equal(t, []float64{130, 140}, times())
		s.SetInterval(10 * time.Second)
		time.Sleep(9 * time.Second)
		assert.Equal(t, []float64{150}, times())

		cluster.mu.Lock()
		cluster.delay = 14 * time.Second // It is 12:02:31.
		cluster.mu.Unlock()
		time.Sleep(45 * time.Second)
		assert.Equal(t, []float64{160, 180}, times(), "a round that takes too long only costs the next one")
	})
}

func TestSampler_SetInterval_NeverWaits(t *testing.T) {
	s, _, _ := newTestSampler()
	s.SetInterval(time.Second)
	s.SetInterval(time.Minute)
	assert.Equal(t, time.Minute, <-s.intervals)
}

func TestSampler_Run_KeepsTheLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var instances []*agentpb.Instance
		for i := range 2*batchSize + 1 {
			instances = append(instances, newTestInstance(kindDragonfly, strconv.Itoa(i)))
		}
		s, cluster, _ := newTestSampler(instances...)
		cluster.delay = time.Millisecond
		stop := run(t, s)
		time.Sleep(31 * time.Second)
		stop()
		assert.Equal(t, 2, cluster.peak)
		var sizes []int
		for _, batch := range cluster.batches {
			sizes = append(sizes, len(batch.GetSamples()))
		}
		assert.Equal(t, []int{batchSize, batchSize, 1}, sizes)
	})
}

func TestSampler_SampleAll_FindsOutTheRolesOfReleases(t *testing.T) {
	s, cluster, _ := newTestSampler(
		newTestInstance(kindRelease, "a"), newTestInstance(kindRelease, "b"), newTestInstance(kindRedis, "c"), newTestInstance(kindDragonfly, "d"))
	cluster.unresolvable["b"] = errors.New("no password")
	cluster.roles["b"] = access.Roles{Master: &access.PodTarget{}}
	s.sampleAll(t.Context(), testStart)
	assert.Equal(t, map[string]access.Roles{"a": {Master: &access.PodTarget{Name: "a-0"}}, "b": {}}, cluster.roles)

	clear(cluster.roles)
	interrupted, cancel := context.WithCancel(t.Context())
	cancel()
	assert.Empty(t, s.sampleAll(interrupted, testStart))
	assert.Empty(t, cluster.roles)
}

func TestSampler_SampleAll_AsksWhomToTrust(t *testing.T) {
	both := redisconn.ParseInfo("# Replication\nrole:master\n")
	release, redis := newTestInstance(kindRelease, "a"), newTestInstance(kindRedis, "b")
	s, _, _ := newTestSampler(release, redis)
	s.readInfo = func(context.Context, access.Access, access.PodTarget, time.Duration) (redisconn.Info, error) {
		return both, nil
	}
	samples := s.sampleAll(t.Context(), testStart)
	assert.True(t, samples[0].GetReachable(), "the Sentinels have named one")
	assert.False(t, samples[1].GetReachable(), "nobody knows which one")
}

func TestSampler_SampleAll_ReportsFailures(t *testing.T) {
	s, cluster, logs := newTestSampler(newTestInstance(kindRelease, "a"), newTestInstance(kindRedis, "b"), newTestInstance(kindRedis, "c"))
	cluster.unresolvable["a"] = errors.New("no password")
	cluster.silent["b-0"] = errors.New("refused")
	cluster.silent["c-1"] = errors.New("refused")
	messages := func() (all []string) {
		for _, entry := range logs.TakeAll() {
			all = append(all, fmt.Sprintf("%s: %s", entry.ContextMap()["instance"], entry.ContextMap()["error"]))
		}
		return all
	}
	var reachable []bool
	for _, sample := range s.sampleAll(t.Context(), testStart) {
		reachable = append(reachable, sample.GetReachable())
	}
	assert.Equal(t, []bool{false, false, true}, reachable, "a replica that does not answer is not decisive")
	assert.Equal(t, []string{"x/a: no password", "x/b: pod b-0: refused", "x/c: pod c-1: refused"}, messages())
	assert.Equal(t, 1.0, testutil.ToFloat64(s.metrics.failures.WithLabelValues("redis_ha_release")))
	assert.Equal(t, 1.0, testutil.ToFloat64(s.metrics.failures.WithLabelValues("redis_instance")))

	s.sampleAll(t.Context(), testStart)
	assert.Empty(t, messages(), "the same problem is logged once")
	clear(cluster.silent)
	s.sampleAll(t.Context(), testStart)
	cluster.silent["b-0"] = errors.New("refused")
	s.sampleAll(t.Context(), testStart)
	assert.Equal(t, []string{"x/b: pod b-0: refused"}, messages(), "it is back")

	cluster.instances = nil
	s.sampleAll(t.Context(), testStart)
	assert.Empty(t, s.histories)
}

func TestKnownMaster(t *testing.T) {
	assert.Nil(t, knownMaster(access.Access{Pods: []access.PodTarget{{Name: "a", Role: agentpb.Role_ROLE_REPLICA}}}))
	master := access.PodTarget{Name: "b", Role: agentpb.Role_ROLE_MASTER}
	assert.Equal(t, &master, knownMaster(access.Access{Pods: []access.PodTarget{{Name: "a"}, master}}))
}

func TestReadInfo(t *testing.T) {
	read := func(address, password string) (redisconn.Info, error) {
		host, text, err := net.SplitHostPort(address)
		require.NoError(t, err)
		port, err := strconv.Atoi(text)
		require.NoError(t, err)
		target := access.Access{Port: port, Password: secret.New(password)}
		if host == "localhost" {
			host = "127.0.0.1"
		}
		return readInfo(t.Context(), target, access.PodTarget{IP: host}, 5*time.Second)
	}
	t.Run("Redis", func(t *testing.T) {
		t.Parallel()
		address := enginetest.StartRedis(t, "--requirepass", "p")
		info, err := read(address, "p")
		require.NoError(t, err)
		answers := []answer{{info: info}}
		assert.NotEmpty(t, answers[0].process().runID)
		assert.Positive(t, newCounters(info).cpuSeconds)
		assert.True(t, history{}.summarize(answers, findMaster(answers, nil)).GetReachable())
		_, err = read(address, "wrong")
		assert.ErrorContains(t, err, "WRONGPASS")
	})
	t.Run("Dragonfly", func(t *testing.T) {
		t.Parallel()
		_, admin := enginetest.StartDragonfly(t, "p")
		info, err := read(admin, "")
		require.NoError(t, err)
		answers := []answer{{info: info}}
		assert.NotEmpty(t, answers[0].process().runID)
		assert.Positive(t, newCounters(info).cpuSeconds)
		sample := history{}.summarize(answers, findMaster(answers, nil))
		assert.True(t, sample.GetReachable())
		assert.EqualValues(t, 512<<20, sample.GetMaxMemoryBytes())
		assert.Positive(t, sample.GetMemFragmentationRatio())
	})
}

// The limit is for everything together, and there may be two passwords to try.
func TestReadInfo_GivesUpInTime(t *testing.T) {
	const timeout = 200 * time.Millisecond
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			time.AfterFunc(3*timeout/4, func() {
				_, _ = connection.Write([]byte(strings.Repeat("-WRONGPASS no\r\n", 9))) // whatever it is asked
			})
		}
	}()
	address := listener.Addr().(*net.TCPAddr)
	target := access.Access{Port: address.Port, Password: secret.New("new"), PreviousPassword: secret.New("old")}
	_, err = readInfo(t.Context(), target, access.PodTarget{IP: address.IP.String()}, timeout)
	var failure net.Error
	require.ErrorAs(t, err, &failure, "both passwords were tried")
	assert.True(t, failure.Timeout())
}

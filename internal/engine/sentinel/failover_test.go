package sentinel

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

var testLimits = FailoverLimits{PauseWrites: 15 * time.Second, CatchUp: 5 * time.Second, Failover: time.Minute}

// fakeCluster stands in for the pods of an instance. Pod 0 is the master.
type fakeCluster struct {
	mu            sync.Mutex
	pods          []*fakePod
	failoverTakes time.Duration // negative if it never succeeds
	refuse        bool          // Sentinels refuse to fail over
	log           []string      // commands that change something
}

type fakePod struct {
	down        bool
	stubborn    bool // does not follow another server
	replication redisconn.Replication
	vote        int // the ordinal its Sentinel takes for the master
	membership  Membership
	unwilling   bool           // the server has priority 0
	priorities  map[string]int // what its Sentinel knows
}

func newFakeCluster() *fakeCluster {
	return &fakeCluster{pods: []*fakePod{
		{replication: redisconn.Replication{Role: redisconn.RoleMaster, Offset: 100}},
		{replication: redisconn.Replication{Role: redisconn.RoleReplica, LinkUp: true, Offset: 100}},
		{replication: redisconn.Replication{Role: redisconn.RoleReplica, LinkUp: true, Offset: 90}},
	}}
}

func (f *fakeCluster) cluster() Cluster {
	cluster := Cluster{Replicas: len(f.pods), Announced: map[string]int{}, Timeout: 2 * time.Second}
	for i := range f.pods {
		cluster.Members = append(cluster.Members, Member{Ordinal: i})
		cluster.Announced[announced(i)] = i
	}
	return cluster
}

func announced(ordinal int) string { return fmt.Sprintf("10.0.0.%d", ordinal) }

func (f *fakeCluster) vote(ordinal int) {
	for _, pod := range f.pods {
		pod.vote = ordinal
	}
}

func (f *fakeCluster) record(format string, arguments ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, fmt.Sprintf(format, arguments...))
}

func (f *fakeCluster) openServer(_ context.Context, _ Cluster, member Member) (serverConnection, error) {
	if f.pods[member.Ordinal].down {
		return nil, errors.New("connection refused")
	}
	return fakeConnection{f, member.Ordinal}, nil
}

func (f *fakeCluster) openSentinel(_ context.Context, _ Cluster, member Member) (sentinelConnection, error) {
	if f.pods[member.Ordinal].down {
		return nil, errors.New("connection refused")
	}
	return fakeConnection{f, member.Ordinal}, nil
}

type fakeConnection struct {
	cluster *fakeCluster
	ordinal int
}

func (c fakeConnection) Replication(context.Context) (redisconn.Replication, error) {
	c.cluster.mu.Lock()
	defer c.cluster.mu.Unlock()
	return c.cluster.pods[c.ordinal].replication, nil
}

func (c fakeConnection) PauseWrites(_ context.Context, duration time.Duration) error {
	c.cluster.record("pause %d for %s", c.ordinal, duration)
	return nil
}

func (c fakeConnection) ResumeWrites(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.cluster.record("resume %d", c.ordinal)
	return nil
}

func (c fakeConnection) Follow(_ context.Context, master Address) error {
	if c.cluster.pods[c.ordinal].stubborn {
		return errors.New("connection reset")
	}
	c.cluster.record("%d follows %s:%s", c.ordinal, master.Host, master.Port)
	return nil
}

func (c fakeConnection) MasterAddress(context.Context) (Address, error) {
	c.cluster.mu.Lock()
	defer c.cluster.mu.Unlock()
	return Address{Host: announced(c.cluster.pods[c.ordinal].vote), Port: "6379"}, nil
}

func (c fakeConnection) StartFailover(context.Context) error {
	if c.cluster.refuse {
		return errors.New("NOGOODSLAVE No suitable replica to promote")
	}
	c.cluster.record("failover through %d", c.ordinal)
	if c.cluster.failoverTakes >= 0 {
		time.AfterFunc(c.cluster.failoverTakes, func() {
			c.cluster.mu.Lock()
			defer c.cluster.mu.Unlock()
			c.cluster.vote(1)
		})
	}
	return nil
}

func (c fakeConnection) PreventPromotion(context.Context) error {
	c.cluster.pods[c.ordinal].unwilling = true
	return nil
}

func (c fakeConnection) Priorities(context.Context) (map[string]int, error) {
	return c.cluster.pods[c.ordinal].priorities, nil
}

func (c fakeConnection) Membership(context.Context) (Membership, error) {
	return c.cluster.pods[c.ordinal].membership, nil
}

func (c fakeConnection) Reset(context.Context) error {
	c.cluster.record("reset %d", c.ordinal)
	return nil
}

func (fakeConnection) Close() error { return nil }

func TestCoordinatedFailover_PausesOnlyAsLongAsNecessary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeCluster()
		fake.failoverTakes = 1400 * time.Millisecond
		started := time.Now()
		require.NoError(t, coordinatedFailover(t.Context(), fake, fake.cluster(), Member{Ordinal: 0}, testLimits))
		assert.Equal(t, []string{"pause 0 for 15s", "failover through 1", "0 follows 10.0.0.1:6379", "resume 0"}, fake.log)
		assert.Equal(t, 1500*time.Millisecond, time.Since(started))
	})
}

func TestCoordinatedFailover_WaitsForAReplicaWithEveryWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeCluster()
		fake.pods[1].replication.Offset = 50
		time.AfterFunc(450*time.Millisecond, func() {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			fake.pods[1].replication.Offset = 100
		})
		started := time.Now()
		waitForCatchUp(t.Context(), fake, fake.cluster(), Member{Ordinal: 0}, fakeConnection{fake, 0}, testLimits.CatchUp)
		assert.Equal(t, 500*time.Millisecond, time.Since(started))
	})
}

func TestCoordinatedFailover_GoesAheadIfNoReplicaCatchesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeCluster()
		fake.pods[1].replication.LinkUp = false // Its offset looks right, but it is not connected.
		started := time.Now()
		require.NoError(t, coordinatedFailover(t.Context(), fake, fake.cluster(), Member{Ordinal: 0}, testLimits))
		assert.GreaterOrEqual(t, time.Since(started), testLimits.CatchUp)
		assert.Contains(t, fake.log, "failover through 1")
	})
}

func TestCoordinatedFailover_TriesTheNextSentinel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeCluster()
		fake.pods[1].down = true
		fake.pods[2].replication.Offset = 100
		require.NoError(t, coordinatedFailover(t.Context(), fake, fake.cluster(), Member{Ordinal: 0}, testLimits))
		assert.Contains(t, fake.log, "failover through 2")
	})
}

// A pod that is about to be removed cannot become the master, so it does not help that it has
// every write.
func TestCoordinatedFailover_WaitsForAReplicaThatStays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeCluster()
		cluster := fake.cluster()
		cluster.Members[1].Leaving = true
		started := time.Now()
		waitForCatchUp(t.Context(), fake, cluster, Member{Ordinal: 0}, fakeConnection{fake, 0}, testLimits.CatchUp)
		assert.GreaterOrEqual(t, time.Since(started), testLimits.CatchUp)
		fake.pods[2].replication.Offset = 100
		started = time.Now()
		waitForCatchUp(t.Context(), fake, cluster, Member{Ordinal: 0}, fakeConnection{fake, 0}, testLimits.CatchUp)
		assert.Zero(t, time.Since(started))
	})
}

func TestCoordinatedFailover_ResumesWritesWhenItIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeCluster()
		fake.refuse = true
		err := coordinatedFailover(t.Context(), fake, fake.cluster(), Member{Ordinal: 0}, testLimits)
		require.ErrorContains(t, err, "NOGOODSLAVE")
		assert.Equal(t, []string{"pause 0 for 15s", "resume 0"}, fake.log)
	})
}

// Once a failover has begun, the old master must not accept writes that the new one will not
// have.
func TestCoordinatedFailover_KeepsWritesPausedOnceItHasBegun(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*fakeCluster)
		stops  time.Duration // when the Controller does
		want   string
	}{
		"timed out":          {func(f *fakeCluster) { f.failoverTakes = -1 }, time.Hour, "did not agree on a new master within 1m0s"},
		"Controller stops":   {func(f *fakeCluster) { f.failoverTakes = 2 * time.Second }, time.Second, "deadline exceeded"},
		"master cannot obey": {func(f *fakeCluster) { f.pods[0].stubborn = true }, time.Hour, ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake := newFakeCluster()
				tt.change(fake)
				ctx, cancel := context.WithTimeout(t.Context(), tt.stops)
				defer cancel()
				err := coordinatedFailover(ctx, fake, fake.cluster(), Member{Ordinal: 0}, testLimits)
				if tt.want == "" {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, tt.want)
				}
				time.Sleep(5 * time.Second) // Whatever is still under way ends.
				assert.Equal(t, []string{"pause 0 for 15s", "failover through 1"}, fake.log)
			})
		})
	}
}

func TestCoordinatedFailover_ResumesWritesWhenTheControllerStopsBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeCluster()
		fake.pods[1].replication.Offset = 50
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		require.ErrorIs(t, coordinatedFailover(ctx, fake, fake.cluster(), Member{Ordinal: 0}, testLimits), context.DeadlineExceeded)
		assert.Equal(t, []string{"pause 0 for 15s", "resume 0"}, fake.log)
	})
}

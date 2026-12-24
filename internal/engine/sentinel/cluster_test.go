package sentinel

import (
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

func TestMajority_IsCountedAgainstThePodsThereShouldBe(t *testing.T) {
	for name, tt := range map[string]struct {
		votes    []int
		replicas int
		want     int
		ok       bool
	}{
		"all agree":               {votes: []int{1, 1, 1}, replicas: 3, want: 1, ok: true},
		"two of three":            {votes: []int{0, 1, 1}, replicas: 3, want: 1, ok: true},
		"two answered, both same": {votes: []int{2, 2}, replicas: 3, want: 2, ok: true},
		"only one answered":       {votes: []int{0}, replicas: 3},
		"two of five":             {votes: []int{0, 0}, replicas: 5},
		"half is not a majority":  {votes: []int{0, 0, 1, 1}, replicas: 4},
		"nobody answered":         {replicas: 3},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := majority(tt.votes, tt.replicas)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestObserve_NamesAMasterOnlyIfThereIsNoDoubt(t *testing.T) {
	for name, tt := range map[string]struct {
		change  func(*fakeCluster)
		master  int // -1 if there must be none
		masters int
		servers int
	}{
		"healthy":            {change: func(*fakeCluster) {}, master: 0, masters: 1, servers: 3},
		"one pod is down":    {change: func(f *fakeCluster) { f.pods[2].down = true }, master: 0, masters: 1, servers: 2},
		"the master is down": {change: func(f *fakeCluster) { f.pods[0].down = true }, master: -1, masters: 0, servers: 2},
		"two masters": {change: func(f *fakeCluster) {
			f.pods[1].replication = redisconn.Replication{Role: redisconn.RoleMaster}
		}, master: -1, masters: 2, servers: 3},
		"the Sentinels disagree": {change: func(f *fakeCluster) {
			f.pods[1].vote, f.pods[2].vote = 1, 2
		}, master: -1, masters: 1, servers: 3},
		"the Sentinels mean a server that is a replica": {change: func(f *fakeCluster) {
			f.vote(1)
		}, master: -1, masters: 1, servers: 3},
		"the Sentinels name an unknown host": {change: func(f *fakeCluster) {
			f.vote(9)
		}, master: -1, masters: 1, servers: 3},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake := newFakeCluster()
				tt.change(fake)
				view := observe(t.Context(), fake, fake.cluster())
				assert.Equal(t, tt.masters, view.MastersReported)
				assert.Len(t, view.Servers, tt.servers)
				if tt.master < 0 {
					assert.Nil(t, view.Master)
					return
				}
				require.NotNil(t, view.Master)
				assert.Equal(t, tt.master, view.Master.Ordinal)
			})
		})
	}
}

func TestCluster_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Cluster{Passwords: []secret.Value{secret.New("hunter2")}}, "hunter2")
}

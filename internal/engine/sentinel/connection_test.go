package sentinel

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

// The rest of the package is tested with a fake. This proves that real servers
// and Sentinels behave as the fake does.
func TestConnection_WorksWithRealSentinels(t *testing.T) {
	set := enginetest.StartReplicaSet(t)
	cluster := Cluster{
		Replicas: len(set.Servers), Announced: map[string]int{}, Group: "mymaster", Timeout: 2 * time.Second,
		// The first is refused, as while a password is being rotated.
		Passwords: []secret.Value{secret.New("next-password"), secret.New(set.Password)},
	}
	for i := range set.Servers {
		cluster.Members = append(cluster.Members, Member{Ordinal: i, RedisAddress: set.Servers[i], SentinelAddress: set.Sentinels[i]})
		cluster.Announced[set.Announced[i]] = i
	}
	sentinel := func(ordinal int) *Connection {
		connection, err := Open(t.Context(), set.Sentinels[ordinal], cluster.Group, cluster.Timeout)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, connection.Close()) })
		return connection
	}
	complete := Membership{Replicas: 2, OtherSentinels: 2}
	hasFoundEverything := func(ordinal int) {
		connection := sentinel(ordinal)
		require.Eventually(t, func() bool {
			membership, err := connection.Membership(t.Context())
			return err == nil && membership == complete
		}, time.Minute, 200*time.Millisecond)
	}
	for i := range set.Sentinels {
		hasFoundEverything(i)
	}

	view := Observe(t.Context(), cluster)
	require.NotNil(t, view.Master)
	assert.Equal(t, 0, view.Master.Ordinal)
	assert.Len(t, view.Servers, 3)
	assert.True(t, view.Servers[1].LinkUp)

	limits := FailoverLimits{PauseWrites: 15 * time.Second, CatchUp: 5 * time.Second, Failover: 30 * time.Second}
	require.NoError(t, CoordinatedFailover(t.Context(), cluster, *view.Master, limits))
	require.Eventually(t, func() bool {
		view = Observe(t.Context(), cluster)
		return view.Master != nil && view.Servers[0].Role == redisconn.RoleReplica
	}, 30*time.Second, 200*time.Millisecond, "the old master follows the new one")
	assert.NotEqual(t, 0, view.Master.Ordinal)

	require.NoError(t, sentinel(0).SetPassword(t.Context(), secret.New(set.Password)))
	require.NoError(t, sentinel(0).Reset(t.Context()))
	hasFoundEverything(0)
}

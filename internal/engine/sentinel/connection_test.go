package sentinel

import (
	"fmt"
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
	// Every Sentinel knows everybody, agrees on the master, and is at rest.
	settle := func() {
		require.Eventually(t, func() bool {
			busy, err := ResetStaleMembership(t.Context(), cluster)
			return assert.NoError(t, err) && !busy
		}, time.Minute, 200*time.Millisecond)
	}
	settle()

	view := Observe(t.Context(), cluster)
	require.NotNil(t, view.Master)
	assert.Equal(t, 0, view.Master.Ordinal)
	assert.Len(t, view.Servers, 3)
	assert.True(t, view.Servers[1].LinkUp)

	description, err := sentinel(1).Describe(t.Context())
	require.NoError(t, err)
	assert.Equal(t, set.Announced[0], description.Master["ip"])
	assert.Len(t, description.Replicas, 2)
	assert.Len(t, description.Sentinels, 2)
	assert.True(t, description.HasQuorum)
	assert.NotContains(t, fmt.Sprint(description), set.Password)

	limits := FailoverLimits{PauseWrites: 15 * time.Second, CatchUp: 5 * time.Second, Failover: 30 * time.Second}
	require.NoError(t, CoordinatedFailover(t.Context(), cluster, *view.Master, limits))
	view = Observe(t.Context(), cluster)
	assert.Equal(t, redisconn.RoleReplica, view.Servers[0].Role, "the old master must not accept writes any more")
	assert.Equal(t, 1, view.MastersReported)
	require.NotNil(t, view.Master)
	assert.NotEqual(t, 0, view.Master.Ordinal)

	// Every remaining replica but one is ruled out, so there is only one choice.
	willing := (view.Master.Ordinal + 1) % 3
	unwilling := []Member{*view.Master, cluster.Members[3-willing-view.Master.Ordinal]}
	require.Eventually(t, func() bool {
		known, err := PreventPromotion(t.Context(), cluster, unwilling)
		return assert.NoError(t, err) && known
	}, 30*time.Second, 500*time.Millisecond)
	require.NoError(t, CoordinatedFailover(t.Context(), cluster, *view.Master, limits))
	require.Eventually(t, func() bool {
		view = Observe(t.Context(), cluster)
		return view.Master != nil && view.Master.Ordinal == willing
	}, 30*time.Second, 200*time.Millisecond)

	require.NoError(t, sentinel(0).SetPassword(t.Context(), secret.New(set.Password)))
	settle()
	require.NoError(t, sentinel(0).Reset(t.Context()))
	settle()
	assert.Equal(t, willing, Observe(t.Context(), cluster).Master.Ordinal)
}

func TestConnection_Describe_NoticesTheLossOfTheQuorum(t *testing.T) {
	connection, err := Open(t.Context(), enginetest.StartSentinel(t, 2), "mymaster", 5*time.Second)
	require.NoError(t, err)
	defer func() { _ = connection.Close() }()
	description, err := connection.Describe(t.Context())
	require.NoError(t, err)
	assert.False(t, description.HasQuorum)
	assert.Empty(t, description.Sentinels)

	connection.group = "another"
	_, err = connection.Describe(t.Context())
	assert.Error(t, err)
}

func TestOpen_TriesOnlyOnce(t *testing.T) {
	began := time.Now()
	_, err := Open(t.Context(), "192.0.2.1:26379", "mymaster", 300*time.Millisecond) // see TestOpen in redisconn
	require.Error(t, err)
	assert.Less(t, time.Since(began), 600*time.Millisecond)
}

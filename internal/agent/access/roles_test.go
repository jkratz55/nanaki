package access

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
)

const (
	master  = agentpb.Role_ROLE_MASTER
	replica = agentpb.Role_ROLE_REPLICA
)

func TestAskRoles_WhenNobodyAnswers(t *testing.T) {
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())
	roles := AskRoles(t.Context(), Access{
		Pods: []PodTarget{{Name: "a-server-0", IP: "127.0.0.1"}}, Replicas: 1, Port: port, SentinelPort: port, MasterGroup: "mymaster",
	}, time.Second)
	assert.Nil(t, roles.Master)
	assert.Empty(t, roles.ByPod)
}

func TestNewRoles(t *testing.T) {
	pods := []PodTarget{{Name: "p-0", IP: "10.0.0.1"}, {Name: "p-1", IP: "10.0.0.2", Ordinal: 1}, {Name: "p-2", IP: "10.0.0.3", Ordinal: 2}}
	key := func(ordinal int) Pod { return Pod{Name: pods[ordinal].Name, IP: pods[ordinal].IP} }
	says := func(role redisconn.Role) redisconn.Replication { return redisconn.Replication{Role: role} }
	second := &sentinel.Member{Ordinal: 1}

	release := Access{Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, Pods: pods}
	managed := Access{Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, Pods: pods}

	roles := newRoles(managed, sentinel.View{
		Servers: map[int]redisconn.Replication{0: says("slave"), 1: says("master")}, Elected: second, Master: second, MastersReported: 1,
	})
	assert.Equal(t, map[Pod]agentpb.Role{key(0): replica, key(1): master}, roles.ByPod)
	require.NotNil(t, roles.Master)
	assert.Equal(t, PodTarget{Name: "p-1", IP: "10.0.0.2", Ordinal: 1, Role: master}, *roles.Master)

	for name, test := range map[string]struct {
		access Access
		view   sentinel.View
		want   bool
	}{
		"no word from the Sentinels of a release":   {release, sentinel.View{MastersReported: 1}, true},
		"no word from the Sentinels of an instance": {managed, sentinel.View{MastersReported: 1}, false},
		"two masters":                {release, sentinel.View{MastersReported: 2}, false},
		"the Sentinels name another": {release, sentinel.View{MastersReported: 1, Elected: second}, false},
	} {
		test.view.Servers = map[int]redisconn.Replication{0: says("master"), 1: says("slave")}
		roles := newRoles(test.access, test.view)
		assert.Equal(t, test.want, roles.Master != nil, name)
		assert.Equal(t, master, roles.ByPod[key(0)], name)
	}
}

func TestRoles_Equal(t *testing.T) {
	roles := func(masterIP string, role agentpb.Role) Roles {
		r := Roles{ByPod: map[Pod]agentpb.Role{{Name: "p"}: role}}
		if masterIP != "" {
			r.Master = &PodTarget{IP: masterIP}
		}
		return r
	}
	assert.True(t, roles("1", master).Equal(roles("1", master)))
	assert.True(t, Roles{}.Equal(Roles{ByPod: map[Pod]agentpb.Role{}}))
	assert.False(t, roles("1", master).Equal(roles("2", master)))
	assert.False(t, roles("1", master).Equal(roles("", master)))
	assert.False(t, roles("", master).Equal(roles("1", master)))
	assert.False(t, roles("1", master).Equal(roles("1", replica)))
}

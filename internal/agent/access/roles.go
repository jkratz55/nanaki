package access

import (
	"context"
	"maps"
	"net"
	"strconv"
	"time"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
)

// Roles is what the pods of an instance say about their part in replication.
type Roles struct {
	// ByPod has the role of every pod that answered.
	ByPod map[Pod]agentpb.Role
	// Master is the pod that is the master beyond doubt, or nil.
	Master *PodTarget
}

// Pod identifies a pod. A new pod of the same name has another address.
type Pod struct {
	Name, IP string
}

// AskRoles asks the pods of a Redis instance, for each of which timeout is the limit. The
// master is the pod that most Sentinels name and that agrees. If the Sentinels do not
// answer, for instance because they want a password, it is the only pod that calls
// itself master.
func AskRoles(ctx context.Context, access Access, timeout time.Duration) Roles {
	cluster := sentinel.Cluster{
		Replicas: max(access.Replicas, len(access.Pods)), Announced: access.Hosts, Group: access.MasterGroup,
		Passwords: access.Passwords(), Timeout: timeout,
	}
	for _, pod := range access.Pods {
		cluster.Members = append(cluster.Members, sentinel.Member{
			Ordinal:         pod.Ordinal,
			RedisAddress:    net.JoinHostPort(pod.IP, strconv.Itoa(access.Port)),
			SentinelAddress: net.JoinHostPort(pod.IP, strconv.Itoa(access.SentinelPort)),
		})
	}
	return newRoles(access.Pods, sentinel.Observe(ctx, cluster))
}

func newRoles(pods []PodTarget, view sentinel.View) Roles {
	roles := Roles{ByPod: map[Pod]agentpb.Role{}}
	for _, pod := range pods {
		server, answered := view.Servers[pod.Ordinal]
		if !answered {
			continue
		}
		pod.Role = agentpb.Role_ROLE_REPLICA
		if server.Role == redisconn.RoleMaster {
			pod.Role = agentpb.Role_ROLE_MASTER
		}
		roles.ByPod[Pod{Name: pod.Name, IP: pod.IP}] = pod.Role
		isMaster := view.Master != nil && view.Master.Ordinal == pod.Ordinal
		isOnlyOne := view.Elected == nil && view.MastersReported == 1 && pod.Role == agentpb.Role_ROLE_MASTER
		if isMaster || isOnlyOne {
			roles.Master = &pod
		}
	}
	return roles
}

// Equal reports whether both say the same.
func (r Roles) Equal(other Roles) bool {
	sameMaster := (r.Master == nil) == (other.Master == nil) && (r.Master == nil || *r.Master == *other.Master)
	return sameMaster && maps.Equal(r.ByPod, other.ByPod)
}

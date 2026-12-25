package redisinstance

import (
	"context"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
)

// fakeEngine stands in for the pods, which do not exist in tests.
type fakeEngine struct {
	cluster    sentinel.Cluster // of the last observation
	roles      sentinel.View
	failedOver []int // the masters that had to hand over
	// failoverCluster is what the last failover was started with.
	failoverCluster sentinel.Cluster
	unwilling       []int // the pods that must not be promoted
	unwillingKnown  bool
	isStale         bool
}

func (e *fakeEngine) setMaster(ordinal, replicas int) {
	member := &sentinel.Member{Ordinal: ordinal}
	e.roles = sentinel.View{Master: member, Elected: member, MastersReported: 1, Servers: map[int]redisconn.Replication{}}
	for i := range replicas {
		e.roles.Servers[i] = redisconn.Replication{Role: redisconn.RoleReplica, LinkUp: true}
	}
	e.roles.Servers[ordinal] = redisconn.Replication{Role: redisconn.RoleMaster}
}

func (e *fakeEngine) Observe(_ context.Context, cluster sentinel.Cluster) sentinel.View {
	e.cluster = cluster
	return e.roles
}

// Failover makes pod 1 the master.
func (e *fakeEngine) Failover(_ context.Context, cluster sentinel.Cluster, oldMaster sentinel.Member, _ sentinel.FailoverLimits) error {
	e.failedOver, e.failoverCluster = append(e.failedOver, oldMaster.Ordinal), cluster
	e.setMaster(1, len(cluster.Members))
	return nil
}

func (e *fakeEngine) PreventPromotion(_ context.Context, _ sentinel.Cluster, members []sentinel.Member) (known bool, err error) {
	e.unwilling = nil
	for _, member := range members {
		e.unwilling = append(e.unwilling, member.Ordinal)
	}
	return e.unwillingKnown, nil
}

func (e *fakeEngine) ResetStaleMembership(context.Context, sentinel.Cluster) (busy bool, err error) {
	return e.isStale, nil
}

package hub

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func newRef(name string) *agentpb.InstanceRef {
	return &agentpb.InstanceRef{Kind: agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, Namespace: "dragonfly", Name: name, Uid: name}
}

func newUpdate(name, snapshot string) *agentpb.AgentMessage {
	return &agentpb.AgentMessage{Body: &agentpb.AgentMessage_InstanceUpdate{InstanceUpdate: &agentpb.InstanceUpdate{
		SnapshotId: snapshot, Instance: &agentpb.Instance{Ref: newRef(name), Phase: agentpb.Phase_PHASE_READY},
	}}}
}

func newSnapshotEnd(id string, count uint32) *agentpb.AgentMessage {
	return &agentpb.AgentMessage{Body: &agentpb.AgentMessage_SnapshotEnd{
		SnapshotEnd: &agentpb.SnapshotEnd{SnapshotId: id, InstanceCount: count},
	}}
}

func TestIngester_StoresInstances(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster, other := newCluster(t, store, "prod-east"), newCluster(t, store, "prod-west")
	r := startReplica(t, store, replicaOptions{deaf: true})
	bystander := other.connect(t, r)
	bystander.sendSnapshot(t, 1, "theirs")
	bystander.settle(t)
	a := cluster.connect(t, r)
	a.sendSnapshot(t, 2, "one", "two")
	a.settle(t)
	assert.Equal(t, map[string]string{"one": "ready", "two": "ready"}, cluster.statuses(t))
	require.NotNil(t, cluster.row(t).LastSnapshotAt)

	a.send(t, newUpdate("three", ""))
	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_InstanceRemoved{InstanceRemoved: &agentpb.InstanceRemoved{Ref: newRef("one")}}})
	a.settle(t)
	assert.Equal(t, map[string]string{"one": "deleted", "two": "ready", "three": "ready"}, cluster.statuses(t))

	a.sendSnapshot(t, 1, "three")
	a.settle(t)
	assert.Equal(t, map[string]string{"one": "deleted", "two": "deleted", "three": "ready"}, cluster.statuses(t))
	assert.Equal(t, map[string]string{"theirs": "ready"}, other.statuses(t))
}

func TestIngester_AsksForAnotherSnapshot(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true}))
	a.sendSnapshot(t, 2, "one", "two")
	for range 2 { // Two bad ones are tolerated any number of times if a good one follows.
		a.sendSnapshot(t, 2, "one")
		assert.NotEmpty(t, a.receive(t).GetResyncRequest().GetReason())
		a.send(t, newSnapshotEnd("s", 0)) // This has no beginning.
		assert.NotNil(t, a.receive(t).GetResyncRequest())
		a.sendSnapshot(t, 2, "one", "two")
		a.settle(t)
	}
	assert.Equal(t, map[string]string{"one": "ready", "two": "ready"}, cluster.statuses(t))

	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_SnapshotBegin{SnapshotBegin: &agentpb.SnapshotBegin{SnapshotId: "s"}}})
	a.send(t, newUpdate("one", "")) // This is not part of it.
	a.send(t, newSnapshotEnd("s", 1))
	assert.NotNil(t, a.receive(t).GetResyncRequest())
	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_SnapshotBegin{SnapshotBegin: &agentpb.SnapshotBegin{SnapshotId: "s"}}})
	a.send(t, newSnapshotEnd("t", 0))
	assert.NotNil(t, a.receive(t).GetResyncRequest())
	a.sendSnapshot(t, 5)
	a.requireEnd(t, codes.DataLoss, 0)
	assert.Equal(t, map[string]string{"one": "ready", "two": "ready"}, cluster.statuses(t))
}

func TestIngester_SkipsInstancesItCannotStore(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true}))
	a.sendSnapshot(t, 3, "one", "", "nul\x00") // One has no name, the database does not take the other.
	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_InstanceRemoved{InstanceRemoved: &agentpb.InstanceRemoved{}}})
	a.settle(t)
	assert.Equal(t, map[string]string{"one": "ready"}, cluster.statuses(t))
	assert.NotNil(t, cluster.row(t).LastSnapshotAt)
}

func TestIngester_StoresNothingOnceSuperseded(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true})
	old := cluster.connect(t, r)
	old.settle(t) // So that its first check is over.
	cluster.connect(t, r)
	old.send(t, newUpdate("late", ""))
	old.requireEnd(t, codes.Aborted, agentpb.Goodbye_REASON_SUPERSEDED)
	assert.Empty(t, cluster.statuses(t))
}

func TestIngester_EndsWhenInstancesCannotBeStored(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true}))
	cluster.execute(t, `ALTER TABLE instances RENAME TO away`)
	a.send(t, newUpdate("one", ""))
	a.requireEnd(t, codes.Unavailable, 0) // It connects again and sends a snapshot.
}

func TestIsRefusal(t *testing.T) {
	for code, want := range map[string]bool{"22P05": true, "23505": true, "40001": false, "57P01": false, "": false} {
		assert.Equal(t, want, isRefusal(fmt.Errorf("x: %w", &pgconn.PgError{Code: code})), strings.TrimSpace(code))
	}
	assert.False(t, isRefusal(errors.New("x")))
	assert.False(t, isRefusal(nil))
}

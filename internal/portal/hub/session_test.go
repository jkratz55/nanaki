package hub

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/operations"
)

func TestSession_RefusesBadIntroductions(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true})
	token := "Bearer " + cluster.token.Reveal()

	a := dial(t, r, token)
	a.beat(t)
	a.requireEnd(t, codes.InvalidArgument, 0)

	hello := cluster.hello()
	hello.ClusterName = "prod-west"
	a = dial(t, r, token)
	a.introduce(t, hello)
	a.requireEnd(t, codes.PermissionDenied, 0)

	hello = cluster.hello()
	hello.ProtocolVersion = 2
	a = dial(t, r, token)
	a.introduce(t, hello)
	a.requireEnd(t, codes.FailedPrecondition, agentpb.Goodbye_REASON_UNSUPPORTED_PROTOCOL)

	assert.Equal(t, 3.0, testutil.ToFloat64(r.metrics.sessions.WithLabelValues("rejected")))
	assert.Nil(t, cluster.row(t).SessionID)
	assert.Zero(t, testutil.ToFloat64(r.metrics.connected))
}

func TestSession_EndsWhenTheAgentDoesNotIntroduceItself(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true, helloTimeout: 50 * time.Millisecond})
	dial(t, r, "Bearer "+cluster.token.Reveal()).requireEnd(t, codes.DeadlineExceeded, 0)
}

func TestSession_RefusesASecondHello(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true}))
	a.introduce(t, cluster.hello())
	a.requireEnd(t, codes.InvalidArgument, 0)
	cluster.requireDisconnected(t)
}

func TestSession_AnswersAndRecordsHeartbeats(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true})
	a := cluster.connect(t, r)
	// As if the sweeper had given up on it, because the database was away.
	cluster.execute(t, `UPDATE clusters SET connected = false, last_heartbeat_at = now() - interval '1 hour'`)
	cluster.execute(t, `UPDATE cluster_tokens SET last_used_at = now() - interval '1 hour'`)
	sentAt := timestamppb.New(time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC))
	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_Heartbeat{Heartbeat: &agentpb.Heartbeat{SentAt: sentAt}}})

	assert.Equal(t, sentAt.AsTime(), a.receive(t).GetHeartbeatAck().GetSentAt().AsTime())
	require.Eventually(t, func() bool { return cluster.row(t).Connected }, 10*time.Second, 5*time.Millisecond)
	assert.WithinDuration(t, time.Now(), *cluster.row(t).LastHeartbeatAt, time.Minute)
	tokens, err := store.ListClusterTokens(t.Context(), cluster.id)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), *tokens[0].ClusterToken.LastUsedAt, time.Minute)
}

func TestSession_DoesNotRecordEveryHeartbeat(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true, recordInterval: time.Hour})
	a := cluster.connect(t, r)
	a.beat(t) // The answer comes after the check that every session starts with.
	a.receive(t)
	a.beat(t)
	a.receive(t)
	require.Eventually(t, func() bool { return cluster.row(t).LastHeartbeatAt.After(*cluster.row(t).ConnectedAt) }, 10*time.Second, 5*time.Millisecond)
	before := cluster.row(t).LastHeartbeatAt
	for range 5 {
		a.beat(t)
		a.receive(t)
	}
	assert.Equal(t, before, cluster.row(t).LastHeartbeatAt)
}

func TestSession_EndsWhenTheConnectionBreaks(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true})).cut()
	cluster.requireDisconnected(t)
}

func TestSession_EndsWhenTheAgentIsSilent(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{
		deaf: true, agents: func(c *config.AgentsConfig) { c.DisconnectAfter = 300 * time.Millisecond },
	})
	a := cluster.connect(t, r)
	start := time.Now()
	for time.Since(start) < 500*time.Millisecond { // Alive for longer than it may be silent.
		a.beat(t)
		require.NotNil(t, a.receive(t).GetHeartbeatAck())
		time.Sleep(20 * time.Millisecond)
	}
	a.requireEnd(t, codes.DeadlineExceeded, 0)
	cluster.requireDisconnected(t)
}

func TestSession_IsSuperseded(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster, other := newCluster(t, store, "prod-east"), newCluster(t, store, "prod-west")
	one, two := startReplica(t, store, replicaOptions{}), startReplica(t, store, replicaOptions{})
	bystander := other.connect(t, one)
	for _, next := range []*replica{one, two} { // The same replica, and another one.
		old := cluster.connect(t, one)
		current := cluster.connect(t, next)
		old.requireEnd(t, codes.Aborted, agentpb.Goodbye_REASON_SUPERSEDED)
		current.beat(t)
		assert.NotNil(t, current.receive(t).GetHeartbeatAck())
		row := cluster.row(t)
		assert.True(t, row.Connected, "the end of the old session does not disconnect the cluster")
		assert.Equal(t, next.replicaID, *row.ConnectedReplica)
		require.NoError(t, current.stream.CloseSend())
		cluster.requireDisconnected(t)
	}
	bystander.beat(t)
	assert.NotNil(t, bystander.receive(t).GetHeartbeatAck())
	assert.Equal(t, 2.0, testutil.ToFloat64(one.metrics.sessions.WithLabelValues("superseded")))
}

// The heartbeat is the backstop for a message between replicas that got lost.
func TestSession_IsSupersededWithoutBeingTold(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	one, two := startReplica(t, store, replicaOptions{deaf: true}), startReplica(t, store, replicaOptions{deaf: true})
	old := cluster.connect(t, one)
	old.beat(t)
	old.receive(t)
	current := cluster.connect(t, two)
	old.beat(t)
	require.NotNil(t, old.receive(t).GetHeartbeatAck())
	old.requireEnd(t, codes.Aborted, agentpb.Goodbye_REASON_SUPERSEDED)
	assert.Equal(t, two.replicaID, *cluster.row(t).ConnectedReplica)
	current.beat(t)
	assert.NotNil(t, current.receive(t).GetHeartbeatAck())
}

func TestSession_RecordsThatAnotherAgentTookOver(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{trustedProxies: []string{"127.0.0.0/8"}})
	entries := func() []dbgen.AuditLog {
		rows, err := store.ListAuditEntries(t.Context(), dbgen.ListAuditEntriesParams{Action: new("cluster.session_replaced"), MaxRows: 10})
		require.NoError(t, err)
		return rows
	}
	connect := func(hello *agentpb.Hello, address string) {
		ctx := metadata.AppendToOutgoingContext(t.Context(), "x-forwarded-for", address)
		a := dialFrom(ctx, t, r, insecure.NewCredentials(), "Bearer "+cluster.token.Reveal())
		a.introduce(t, hello)
		require.NotNil(t, a.receive(t).GetWelcome())
	}
	own, other := cluster.hello(), cluster.hello()
	connect(own, "203.0.113.7")
	connect(own, "203.0.113.7")
	require.Empty(t, entries(), "it only connected again")

	connect(other, "198.51.100.1")
	found := entries()
	require.Len(t, found, 1)
	assert.Equal(t, cluster.id, *found[0].ClusterID)
	assert.Equal(t, "system", found[0].ActorEmail)
	assert.JSONEq(t, fmt.Sprintf(`{"session": {"before": %q, "after": %q}, "address": {"before": "203.0.113.7", "after": "198.51.100.1"}}`,
		own.GetSessionId(), other.GetSessionId()), string(found[0].Details))
}

// An Agent that connects again has the same session ID as before.
func TestSession_IsSupersededByTheSameAgent(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{})
	hello := cluster.hello()
	token := "Bearer " + cluster.token.Reveal()
	old, current := dial(t, r, token), dial(t, r, token)
	old.introduce(t, hello)
	require.NotNil(t, old.receive(t).GetWelcome())
	current.introduce(t, hello)
	require.NotNil(t, current.receive(t).GetWelcome())
	old.requireEnd(t, codes.Aborted, agentpb.Goodbye_REASON_SUPERSEDED)
	current.beat(t)
	require.NotNil(t, current.receive(t).GetHeartbeatAck())
	assert.True(t, cluster.row(t).Connected)
}

func TestSession_EndsWhenItsTokenIsRevoked(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster, other := newCluster(t, store, "prod-east"), newCluster(t, store, "prod-west")
	r := startReplica(t, store, replicaOptions{})
	a, bystander := cluster.connect(t, r), other.connect(t, r)
	cluster.revoke(t)
	a.requireEnd(t, codes.Unauthenticated, agentpb.Goodbye_REASON_TOKEN_REVOKED)
	cluster.requireDisconnected(t)
	bystander.beat(t)
	assert.NotNil(t, bystander.receive(t).GetHeartbeatAck())
}

func TestSession_EndsWhenItsClusterIsDeleted(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{})
	a := cluster.connect(t, r)
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		return catalog.DeleteCluster(t.Context(), tx, audit.Source{}, cluster.id)
	}))
	a.requireEnd(t, codes.Unauthenticated, agentpb.Goodbye_REASON_TOKEN_REVOKED)
}

func TestSession_EndsWhenItsClusterIsDeletedWhileItIsChecked(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true}))
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		if err := catalog.DeleteCluster(t.Context(), tx, audit.Source{}, cluster.id); err != nil {
			return err
		}
		// The check still sees the cluster, and then waits for this transaction.
		a.beat(t)
		require.Eventually(t, func() bool {
			connection, err := store.Connect(t.Context())
			require.NoError(t, err)
			defer func() { _ = connection.Close(t.Context()) }()
			var isWaiting bool
			require.NoError(t, connection.QueryRow(t.Context(),
				`SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&isWaiting))
			return isWaiting
		}, 10*time.Second, 10*time.Millisecond)
		return nil
	}))
	next := a.receive(t)
	if next.GetHeartbeatAck() != nil { // Not if the check that waited is the one every session begins with.
		next = a.receive(t)
	}
	require.Equal(t, agentpb.Goodbye_REASON_TOKEN_REVOKED, next.GetGoodbye().GetReason())
	_, err := a.stream.Recv()
	require.Equal(t, codes.Unauthenticated, status.Code(err), err)
}

func TestSession_EndsWhenItReportsAboutADeletedCluster(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true}))
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		return catalog.DeleteCluster(t.Context(), tx, audit.Source{}, cluster.id)
	}))
	a.send(t, newUpdate("orders", ""))
	a.requireEnd(t, codes.Unauthenticated, agentpb.Goodbye_REASON_TOKEN_REVOKED)
}

func TestSession_IsNotConnectedIfItCannotBegin(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true})
	cluster.execute(t, `ALTER TABLE operations RENAME TO away`) // The connection is recorded before they are needed.
	a := dial(t, r, "Bearer "+cluster.token.Reveal())
	a.introduce(t, cluster.hello())
	_, err := a.stream.Recv()
	require.Error(t, err)
	cluster.execute(t, `ALTER TABLE away RENAME TO operations`)
	clusters, err := store.ListClusters(t.Context(), &cluster.id)
	require.NoError(t, err)
	require.NotNil(t, clusters[0].Cluster.ConnectionID, "it was recorded")
	assert.False(t, clusters[0].Cluster.Connected)
}

func TestSession_SurvivesWithoutTheDatabase(t *testing.T) {
	url := dbtest.NewDatabase(t)
	store := dbtest.OpenStore(t, url)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true})
	a := cluster.connect(t, r)
	cluster.execute(t, `ALTER TABLE clusters RENAME TO away`)
	for range 3 {
		a.beat(t)
		require.NotNil(t, a.receive(t).GetHeartbeatAck())
	}
	dial(t, r, "Bearer "+cluster.token.Reveal()).requireEnd(t, codes.Unavailable, 0)
	cluster.execute(t, `ALTER TABLE away RENAME TO clusters`)
	a.beat(t)
	assert.NotNil(t, a.receive(t).GetHeartbeatAck())
}

func TestSession_IgnoresWhatItDoesNotKnow(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true})
	a := cluster.connect(t, r)
	a.sequence += 5 // A gap is not a reason to end the session either.
	a.send(t, &agentpb.AgentMessage{})
	a.beat(t)
	assert.NotNil(t, a.receive(t).GetHeartbeatAck())
	assert.Equal(t, 1.0, testutil.ToFloat64(r.metrics.messages.WithLabelValues("unknown", "received")))
}

func TestSession_StoresSamples(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true}))
	samples := &agentpb.AgentMessage{Body: &agentpb.AgentMessage_MetricsBatch{MetricsBatch: &agentpb.MetricsBatch{Samples: []*agentpb.MetricSample{
		{Instance: newRef("one"), At: timestamppb.Now(), Reachable: true},
		{Instance: newRef("one"), At: timestamppb.New(time.Now().AddDate(1, 0, 0)), Reachable: true}, // It costs no others.
	}}}}
	a.send(t, newUpdate("one", ""))
	a.send(t, samples)
	a.settle(t)
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	var stored int
	require.NoError(t, connection.QueryRow(t.Context(), `SELECT count(*) FROM metric_samples`).Scan(&stored))
	assert.Equal(t, 1, stored)

	cluster.execute(t, `ALTER TABLE metric_samples RENAME TO away`)
	a.send(t, samples)
	a.settle(t) // The session goes on.
}

func newResult(id string) *agentpb.AgentMessage {
	return &agentpb.AgentMessage{Body: &agentpb.AgentMessage_CommandResult{CommandResult: &agentpb.CommandResult{
		CommandId: id, Status: agentpb.CommandResult_STATUS_SUCCEEDED,
	}}}
}

func TestSession_CarriesOutOperations(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{}))
	a.send(t, newUpdate("one", ""))
	a.settle(t)
	id := cluster.queue(t, "one")
	command := a.receive(t).GetCommand()
	assert.Equal(t, id, command.GetId())
	assert.Equal(t, "one", command.GetTarget().GetName())
	assert.NotNil(t, command.GetRestart())

	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_CommandAck{CommandAck: &agentpb.CommandAck{CommandId: id}}})
	a.send(t, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_CommandProgress{CommandProgress: &agentpb.CommandProgress{
		CommandId: id, Message: "1/3 pods restarted", At: timestamppb.Now(),
	}}})
	a.settle(t)
	stored := cluster.operation(t, id)
	assert.Equal(t, "running", stored.Status)
	assert.Contains(t, string(stored.Progress), "1/3 pods restarted")
	a.send(t, newResult(id))
	a.settle(t)
	assert.Equal(t, "succeeded", cluster.operation(t, id).Status)
}

// What was created while there was no session, or without anybody being told.
func TestSession_LooksForOperationsByItself(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	r := startReplica(t, store, replicaOptions{deaf: true})
	a := cluster.connect(t, r)
	var names []string
	for i := range operations.MaxClaim + 1 {
		names = append(names, fmt.Sprintf("instance-%d", i))
		a.send(t, newUpdate(names[i], ""))
	}
	a.settle(t)
	want := map[string]bool{}
	for _, name := range names {
		want[cluster.queue(t, name)] = true
	}
	again := cluster.connect(t, r)
	for range names { // more than it takes at a time
		id := again.receive(t).GetCommand().GetId()
		assert.True(t, want[id], id)
		delete(want, id)
	}

	curious := startReplica(t, store, replicaOptions{deaf: true, claimInterval: 20 * time.Millisecond})
	last := cluster.connect(t, curious) // That it is another process ends what the former had.
	last.settle(t)
	id := cluster.queue(t, "instance-0")
	assert.Equal(t, id, last.receive(t).GetCommand().GetId())
}

func TestSession_EndsWhenResultsCannotBeStored(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := newCluster(t, store, "prod-east")
	a := cluster.connect(t, startReplica(t, store, replicaOptions{deaf: true, claimInterval: 20 * time.Millisecond}))
	a.send(t, newResult("nonsense"))
	a.send(t, newUpdate("one", ""))
	a.settle(t)
	id := cluster.queue(t, "one")
	require.Equal(t, id, a.receive(t).GetCommand().GetId())
	cluster.execute(t, `ALTER TABLE operations ADD CHECK (status <> 'succeeded')`)
	a.send(t, newResult(id)) // This would be refused again.
	a.settle(t)

	cluster.execute(t, `ALTER TABLE operations RENAME TO away`)
	time.Sleep(100 * time.Millisecond)
	a.settle(t) // That it cannot look for operations is no reason to end.
	a.send(t, newResult(uuid.NewString()))
	_, err := a.stream.Recv()
	assert.Equal(t, codes.Unavailable, status.Code(err), err)
}

package instances

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

const (
	release   = agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE
	resource  = agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE
	dragonfly = agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY
)

// fixture is a cluster whose instances a Recorder records, and what it announces.
type fixture struct {
	*Recorder
	store     *db.Store
	listener  *pgx.Conn
	clusterID string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store := dbtest.NewStore(t)
	f := &fixture{store: store, clusterID: naming.NewID()}
	f.execute(t, `INSERT INTO clusters (id, name, display_name) VALUES ($1, 'prod-east', 'East')`, f.clusterID)
	f.Recorder = NewRecorder(f.clusterID, zaptest.NewLogger(t))
	var err error
	f.listener, err = store.Connect(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.listener.Close(context.WithoutCancel(t.Context())) })
	_, err = f.listener.Exec(t.Context(), `LISTEN nanaki_events; LISTEN nanaki_changes`)
	require.NoError(t, err)
	return f
}

func (f *fixture) execute(t *testing.T, statement string, arguments ...any) {
	t.Helper()
	connection, err := f.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	_, err = connection.Exec(t.Context(), statement, arguments...)
	require.NoError(t, err)
}

func (f *fixture) update(t *testing.T, message *agentpb.Instance) {
	t.Helper()
	require.NoError(t, f.store.WithTx(t.Context(), func(tx *db.Tx) error { return f.Update(t.Context(), tx, message) }))
}

func (f *fixture) removeRef(t *testing.T, ref *agentpb.InstanceRef) {
	t.Helper()
	require.NoError(t, f.store.WithTx(t.Context(), func(tx *db.Tx) error { return f.Remove(t.Context(), tx, ref) }))
}

// all returns the instances by name, the newest first.
func (f *fixture) all(t *testing.T) []dbgen.Instance {
	t.Helper()
	rows, err := f.store.ListInstances(t.Context(), dbgen.ListInstancesParams{Everything: true, IncludeDeleted: true, MaxRows: 100})
	require.NoError(t, err)
	found := make([]dbgen.Instance, len(rows))
	for i, row := range rows {
		found[i] = row.Instance
	}
	return found
}

func (f *fixture) only(t *testing.T) dbgen.Instance {
	t.Helper()
	all := f.all(t)
	require.Len(t, all, 1)
	return all[0]
}

// notifications returns how many events and requests to the GitOps worker were sent.
func (f *fixture) notifications(t *testing.T) (published, forWorker int) {
	t.Helper()
	f.execute(t, `NOTIFY nanaki_events, 'end'`)
	for {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		notification, err := f.listener.WaitForNotification(ctx)
		cancel()
		require.NoError(t, err)
		switch {
		case notification.Payload == "end":
			return published, forWorker
		case notification.Channel == "nanaki_changes":
			forWorker++
		default:
			published++
		}
	}
}

func (f *fixture) addTeam(t *testing.T, slug string, active bool) string {
	t.Helper()
	id := naming.NewID()
	f.execute(t, `INSERT INTO teams (id, slug, name, active) VALUES ($1, $2, $2, $3)`, id, slug, active)
	return id
}

func (f *fixture) addManaged(t *testing.T, name string) string {
	t.Helper()
	id := naming.NewID()
	f.execute(t, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, version, team_source)
		VALUES ($1, $2, 'redis', $3, 'redis', 'redis_instance', true, 'requested', '8.0.0', 'spec')`, id, f.clusterID, name)
	return id
}

func (f *fixture) addChange(t *testing.T, instanceID, kind, status string) {
	t.Helper()
	f.execute(t, `INSERT INTO change_requests (id, instance_id, type, status, merge_policy) VALUES ($1, $2, $3, $4, 'auto')`, naming.NewID(), instanceID, kind, status)
}

func newMessage(kind agentpb.ResourceKind, name string, phase agentpb.Phase) *agentpb.Instance {
	return &agentpb.Instance{
		Ref:   &agentpb.InstanceRef{Kind: kind, Namespace: "redis", Name: name, Uid: "uid-" + name},
		Phase: phase, Version: "8.2.1", DesiredReplicas: 3, MemoryBytes: 3 << 30, ObservedAt: timestamppb.Now(),
		Labels: map[string]string{}, Annotations: map[string]string{},
	}
}

func TestNewKey(t *testing.T) {
	key, err := NewKey(&agentpb.InstanceRef{Kind: dragonfly, Namespace: "dragonfly", Name: "a"})
	require.NoError(t, err)
	assert.Equal(t, Key{Kind: "dragonfly", Namespace: "dragonfly", Name: "a"}, key)
	for _, ref := range []*agentpb.InstanceRef{
		nil, {Namespace: "a", Name: "b"}, {Kind: release, Name: "b"}, {Kind: release, Namespace: "a"}, {Kind: 9, Namespace: "a", Name: "b"},
	} {
		_, err := NewKey(ref)
		assert.ErrorContains(t, err, "not valid")
	}
}

func TestRecorder_Update_RecordsUnmanagedInstances(t *testing.T) {
	f := newFixture(t)
	environment := naming.NewID()
	f.execute(t, `INSERT INTO environments (id, name, display_name, cluster_id, settings) VALUES ($1, 'prod', 'Prod', $2, '{}')`,
		environment, f.clusterID)
	message := newMessage(dragonfly, "sessions", agentpb.Phase_PHASE_PROVISIONING)
	message.Shards = 4
	f.update(t, message)
	row := f.only(t)
	assert.Equal(t, "provisioning", row.Status)
	assert.False(t, row.Managed)
	assert.Equal(t, instancespec.EngineDragonfly, row.Engine)
	assert.Equal(t, "dragonfly", row.ResourceKind)
	assert.Equal(t, environment, *row.EnvironmentID)
	assert.Equal(t, "8.2.1", *row.Version)
	assert.Equal(t, []int32{3, 3072, 12}, []int32{*row.Replicas, *row.MemoryMb, *row.Vcpus})
	assert.Equal(t, "uid-sessions", *row.ObservedUID)
	assert.WithinDuration(t, time.Now(), *row.ObservedAt, time.Minute)
	assert.Nil(t, row.FirstReadyAt)
	assert.Nil(t, row.TeamID)
	assert.Equal(t, "none", row.TeamSource)
	published, forWorker := f.notifications(t)
	assert.Equal(t, []int{1, 0}, []int{published, forWorker})

	message.Phase, message.Shards = agentpb.Phase_PHASE_READY, 0
	f.update(t, message)
	ready := f.only(t)
	assert.Equal(t, row.ID, ready.ID)
	assert.Equal(t, "ready", ready.Status)
	assert.Nil(t, ready.Vcpus)
	require.NotNil(t, ready.FirstReadyAt)

	message.Phase = agentpb.Phase_PHASE_DEGRADED
	f.update(t, message)
	message.Phase = agentpb.Phase_PHASE_READY
	f.update(t, message)
	assert.Equal(t, ready.FirstReadyAt, f.only(t).FirstReadyAt)
}

func TestRecorder_Update_IgnoresWhatItKnows(t *testing.T) {
	f := newFixture(t)
	f.addTeam(t, "orders", true)
	message := newMessage(release, "cache", agentpb.Phase_PHASE_READY)
	message.Labels[naming.LabelTeam] = "orders"
	f.update(t, message)
	before := f.only(t)
	f.notifications(t)
	message.ObservedAt = timestamppb.New(time.Now().Add(time.Hour))
	f.update(t, message)
	assert.Equal(t, before, f.only(t))
	published, _ := f.notifications(t)
	assert.Zero(t, published)
}

func TestRecorder_Update_FollowsTheTeamLabel(t *testing.T) {
	f := newFixture(t)
	orders, search := f.addTeam(t, "orders", true), f.addTeam(t, "search", true)
	f.addTeam(t, "closed", false)
	message := newMessage(release, "cache", agentpb.Phase_PHASE_READY)
	for _, step := range []struct {
		label  string
		team   *string
		source string
		events int
	}{
		{"orders", &orders, "label", 1},
		{"search", &search, "label", 2}, // Both teams hear about it.
		{"closed", nil, "none", 2},
		{"nobody", nil, "none", 1}, // The label itself has changed.
		{"orders", &orders, "label", 1},
	} {
		message.Labels[naming.LabelTeam] = step.label
		f.update(t, message)
		row := f.only(t)
		assert.Equal(t, step.team, row.TeamID, step.label)
		assert.Equal(t, step.source, row.TeamSource, step.label)
		published, _ := f.notifications(t)
		assert.Equal(t, step.events, published, step.label)
	}
	f.execute(t, `UPDATE instances SET team_source = 'admin', team_id = $1`, search)
	message.Phase = agentpb.Phase_PHASE_DEGRADED
	f.update(t, message)
	assert.Equal(t, search, *f.only(t).TeamID)
}

func TestRecorder_Update_LeavesTheSpecificationOfManagedInstances(t *testing.T) {
	f := newFixture(t)
	f.addTeam(t, "orders", true)
	id := f.addManaged(t, "cache")
	f.addChange(t, id, "create", "merged")
	message := newMessage(resource, "cache", agentpb.Phase_PHASE_PROVISIONING)
	change := uuid.NewString()
	message.Annotations[naming.AnnotationInstanceID], message.Annotations[naming.AnnotationChangeID] = id, change
	message.Labels[naming.LabelTeam] = "orders"
	f.update(t, message)
	row := f.only(t)
	assert.Equal(t, id, row.ID)
	assert.True(t, row.Managed)
	assert.Equal(t, "provisioning", row.Status)
	assert.Equal(t, change, *row.ObservedChangeID)
	assert.Equal(t, "8.0.0", *row.Version)
	assert.Nil(t, row.MemoryMb)
	assert.Nil(t, row.TeamID)
	assert.Equal(t, "spec", row.TeamSource)
	published, forWorker := f.notifications(t)
	assert.Equal(t, []int{1, 1}, []int{published, forWorker}, "the GitOps worker is waiting for this")

	f.execute(t, `UPDATE change_requests SET status = 'applied'`)
	message.Annotations[naming.AnnotationChangeID] = "nonsense"
	f.update(t, message)
	assert.Nil(t, f.only(t).ObservedChangeID)
	_, forWorker = f.notifications(t)
	assert.Zero(t, forWorker)
}

func TestRecorder_Update_IgnoresDeletedInstances(t *testing.T) {
	f := newFixture(t)
	id := f.addManaged(t, "cache")
	f.execute(t, `UPDATE instances SET status = 'deleted', deleted_at = now()`)
	message := newMessage(resource, "cache", agentpb.Phase_PHASE_READY)
	message.Annotations[naming.AnnotationInstanceID] = id
	f.update(t, message)
	assert.Equal(t, "deleted", f.only(t).Status)

	// A copy of the manifest with another name is an instance of its own.
	message.Ref.Name = "copy"
	f.update(t, message)
	all := f.all(t)
	require.Len(t, all, 2)
	assert.Equal(t, "copy", all[1].Name)
	assert.Equal(t, "ready", all[1].Status)
	assert.Equal(t, "deleted", all[0].Status)

	message.Ref.Name = "other"
	message.Annotations[naming.AnnotationInstanceID] = uuid.NewString() // of no instance
	f.update(t, message)
	assert.Len(t, f.all(t), 3)
}

func TestRecorder_Update_ReplacesAnotherKind(t *testing.T) {
	f := newFixture(t)
	f.update(t, newMessage(release, "cache", agentpb.Phase_PHASE_READY))
	old := f.only(t)
	f.update(t, newMessage(resource, "cache", agentpb.Phase_PHASE_READY))
	all := f.all(t)
	require.Len(t, all, 2)
	assert.Equal(t, "redis_instance", all[0].ResourceKind)
	assert.Equal(t, "ready", all[0].Status)
	assert.Equal(t, old.ID, all[1].ID)
	assert.Equal(t, "deleted", all[1].Status)
	assert.NotNil(t, all[1].DeletedAt)

	// Nothing that an Agent reports ends a managed instance.
	id := f.addManaged(t, "orders")
	f.update(t, newMessage(release, "orders", agentpb.Phase_PHASE_READY))
	all = f.all(t)
	require.Len(t, all, 3)
	assert.Equal(t, id, all[2].ID)
	assert.Equal(t, "requested", all[2].Status)
	assert.Nil(t, all[2].Observed)
}

func TestRecorder_Update_IgnoresTheLastOfAnUnknownInstance(t *testing.T) {
	f := newFixture(t)
	message := newMessage(release, "cache", agentpb.Phase_PHASE_TERMINATING)
	f.update(t, message)
	assert.Empty(t, f.all(t))
	message.Phase = agentpb.Phase_PHASE_READY
	f.update(t, message)
	message.Phase = agentpb.Phase_PHASE_TERMINATING
	f.update(t, message)
	assert.Equal(t, "deleting", f.only(t).Status)
}

func TestRecorder_Update_WhileSomebodyRequestsTheSame(t *testing.T) {
	f := newFixture(t)
	other, err := f.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = other.Close(t.Context()) }()
	_, err = other.Exec(t.Context(), `BEGIN`)
	require.NoError(t, err)
	_, err = other.Exec(t.Context(), `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status)
		VALUES ($1, $2, 'redis', 'cache', 'redis', 'redis_instance', true, 'requested')`, naming.NewID(), f.clusterID)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		done <- f.store.WithTx(t.Context(), func(tx *db.Tx) error {
			return f.Update(t.Context(), tx, newMessage(resource, "cache", agentpb.Phase_PHASE_READY))
		})
	}()
	require.Eventually(t, func() bool {
		waiting := 0
		row := other.QueryRow(t.Context(), `SELECT count(*) FROM pg_locks WHERE NOT granted`)
		return assert.NoError(t, row.Scan(&waiting)) && waiting > 0
	}, 10*time.Second, 5*time.Millisecond)
	_, err = other.Exec(t.Context(), `COMMIT`)
	require.NoError(t, err)
	require.NoError(t, <-done)
	row := f.only(t)
	assert.Equal(t, []any{true, "requested", true}, []any{row.Managed, row.Status, row.ForeignObserved != nil}, "it does not belong to the instance")
}

// newOwnMessage is about the resource of a managed instance.
func newOwnMessage(id, name string, phase agentpb.Phase) *agentpb.Instance {
	message := newMessage(resource, name, phase)
	message.Annotations[naming.AnnotationInstanceID] = id
	return message
}

// Somebody else may have something of the same name in the namespace, or create it while a
// request waits for its approval.
func TestRecorder_Update_KeepsForeignResourcesApart(t *testing.T) {
	for _, kind := range []agentpb.ResourceKind{resource, release} {
		for annotation, value := range map[string]string{"none": "", "another": naming.NewID(), "no ID": "me"} {
			f := newFixture(t)
			id := f.addManaged(t, "cache")
			f.addChange(t, id, "create", "awaiting_approval")
			f.execute(t, `UPDATE change_requests SET next_attempt_at = now() + interval '1 hour'`)
			message := newMessage(kind, "cache", agentpb.Phase_PHASE_READY)
			message.Annotations[naming.AnnotationInstanceID] = value
			f.update(t, message)
			row := f.only(t)
			assert.Equal(t, "requested", row.Status, annotation)
			assert.Nil(t, row.ObservedUID, "nobody can do anything to it")
			assert.Nil(t, row.ObservedAt)
			assert.NotNil(t, row.ForeignObserved)
			_, forWorker := f.notifications(t)
			assert.Equal(t, 1, forWorker, "the request fails at once")
			_, err := f.store.ClaimChangeRequest(t.Context(), dbgen.ClaimChangeRequestParams{LockedBy: "test", LeaseSeconds: 1})
			require.NoError(t, err)
			f.update(t, message)
			_, forWorker = f.notifications(t)
			assert.Zero(t, forWorker, "it is known by now")

			gone := proto.CloneOf(message.GetRef())
			gone.Uid = "uid-of-the-one-before"
			f.removeRef(t, gone)
			assert.NotNil(t, f.only(t).ForeignObserved)
			f.removeRef(t, message.GetRef())
			assert.Nil(t, f.only(t).ForeignObserved)
			f.update(t, message)
			require.NoError(t, f.store.WithTx(t.Context(), func(tx *db.Tx) error {
				return f.RemoveOthers(t.Context(), tx, map[Key]bool{{kinds[kind].name, "redis", "cache"}: true})
			}))
			assert.NotNil(t, f.only(t).ForeignObserved)
			require.NoError(t, f.store.WithTx(t.Context(), func(tx *db.Tx) error { return f.RemoveOthers(t.Context(), tx, nil) }))
			assert.Nil(t, f.only(t).ForeignObserved)
		}
	}
}

// The Agent does not report a removal if it was not connected at the time.
func TestRecorder_Update_NoticesThatAManagedResourceWasReplaced(t *testing.T) {
	f := newFixture(t)
	id := f.addManaged(t, "cache")
	f.update(t, newOwnMessage(id, "cache", agentpb.Phase_PHASE_READY))
	assert.Equal(t, "ready", f.only(t).Status)
	f.update(t, newMessage(resource, "cache", agentpb.Phase_PHASE_DEGRADED))
	assert.Equal(t, "degraded", f.only(t).Status, "the same resource, from which somebody has removed the ID")

	foreign := newMessage(resource, "cache", agentpb.Phase_PHASE_READY)
	foreign.Ref.Uid = "uid-of-another"
	f.update(t, foreign)
	row := f.only(t)
	assert.Equal(t, "missing", row.Status)
	assert.Nil(t, row.ObservedUID)

	f.update(t, newOwnMessage(id, "cache", agentpb.Phase_PHASE_READY))
	row = f.only(t)
	assert.Equal(t, "ready", row.Status)
	assert.Nil(t, row.ForeignObserved, "there can only be one of a kind")
}

// The team that an administrator has chosen, the metrics and the results of diagnostics belong
// to the old one.
func TestRecorder_Update_ReplacesASuccessor(t *testing.T) {
	f := newFixture(t)
	team, other := f.addTeam(t, "orders", true), f.addTeam(t, "search", true)
	message := newMessage(release, "cache", agentpb.Phase_PHASE_READY)
	f.update(t, message)
	f.execute(t, `UPDATE instances SET team_id = $1, team_source = 'admin'`, team)
	message.Ref.Uid, message.Labels[naming.LabelTeam] = "", "search"
	f.update(t, message)
	assert.Equal(t, team, *f.only(t).TeamID, "it may be the same")

	f.execute(t, `UPDATE instances SET observed_uid = 'uid-cache'`)
	message.Ref.Uid = "uid-of-another"
	f.update(t, message)
	all := f.all(t)
	require.Len(t, all, 2)
	for _, row := range all {
		if row.Status == "deleted" {
			assert.Equal(t, team, *row.TeamID)
		} else {
			assert.Equal(t, []string{other, "label", "uid-of-another"}, []string{*row.TeamID, row.TeamSource, *row.ObservedUID})
		}
	}
}

func TestRecorder_Remove(t *testing.T) {
	f := newFixture(t)
	message := newMessage(release, "cache", agentpb.Phase_PHASE_READY)
	f.removeRef(t, message.GetRef())
	f.update(t, message)
	f.notifications(t)
	for _, other := range []*agentpb.InstanceRef{
		{Kind: release, Namespace: "redis", Name: "cache", Uid: "uid-of-the-one-before"},
		{Kind: resource, Namespace: "redis", Name: "cache", Uid: "uid-cache"},
		{Kind: release, Namespace: "other", Name: "cache", Uid: "uid-cache"},
	} {
		f.removeRef(t, other)
		assert.Equal(t, "ready", f.only(t).Status)
	}
	f.removeRef(t, message.GetRef())
	row := f.only(t)
	assert.Equal(t, "deleted", row.Status)
	assert.NotNil(t, row.DeletedAt)
	assert.Nil(t, row.Observed)
	assert.Nil(t, row.ObservedUID)
	assert.Equal(t, "8.2.1", *row.Version, "still known for the record")
	published, _ := f.notifications(t)
	assert.Equal(t, 1, published)

	f.update(t, message)
	assert.Len(t, f.all(t), 2, "one of the same name is a new one")
}

func TestRecorder_Remove_ManagedInstances(t *testing.T) {
	f := newFixture(t)
	id := f.addManaged(t, "cache")
	message := newOwnMessage(id, "cache", agentpb.Phase_PHASE_READY)
	f.removeRef(t, message.GetRef())
	assert.Equal(t, "requested", f.only(t).Status, "not there yet, so it cannot be gone")
	f.update(t, message)
	message.Ref.Uid = "" // The Agent does not always know.
	f.removeRef(t, message.GetRef())
	row := f.only(t)
	assert.Equal(t, "missing", row.Status)
	assert.Nil(t, row.DeletedAt)

	message.Ref.Uid = "uid-cache"
	f.update(t, message)
	assert.Equal(t, "ready", f.only(t).Status)
	f.addChange(t, id, "delete", "merged")
	f.notifications(t)
	f.removeRef(t, message.GetRef())
	assert.Equal(t, "deleting", f.only(t).Status)
	_, forWorker := f.notifications(t)
	assert.Equal(t, 1, forWorker, "the GitOps worker finishes the deletion")
}

func TestRecorder_RemoveOthers(t *testing.T) {
	f := newFixture(t)
	f.addManaged(t, "requested")
	for _, name := range []string{"a", "b", "c"} {
		f.update(t, newMessage(release, name, agentpb.Phase_PHASE_READY))
	}
	present := map[Key]bool{{"redis_ha_release", "redis", "b"}: true, {"dragonfly", "redis", "c"}: true}
	require.NoError(t, f.store.WithTx(t.Context(), func(tx *db.Tx) error { return f.RemoveOthers(t.Context(), tx, present) }))
	statuses := map[string]string{}
	for _, row := range f.all(t) {
		statuses[row.Name] = row.Status
	}
	assert.Equal(t, map[string]string{"a": "deleted", "b": "ready", "c": "deleted", "requested": "requested"}, statuses)
}

func TestClamp(t *testing.T) {
	assert.Equal(t, []int32{0, 5, math.MaxInt32}, []int32{clamp(-1), clamp(5), clamp(1 << 40)})
}

func TestRecorder_Update_HastensMergedChanges(t *testing.T) {
	f := newFixture(t)
	id := naming.NewID()
	f.execute(t, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status)
		VALUES ($1, $2, 'redis', 'orders-cache', 'redis', 'redis_instance', true, 'provisioning')`, id, f.clusterID)
	f.execute(t, `INSERT INTO change_requests (id, instance_id, type, status, merge_policy, next_attempt_at)
		VALUES ($1, $1, 'create', 'merged', 'auto', now() + interval '1 hour')`, id)
	f.update(t, &agentpb.Instance{
		Ref: &agentpb.InstanceRef{Kind: resource, Namespace: "redis", Name: "orders-cache"}, Phase: agentpb.Phase_PHASE_READY,
		Annotations: map[string]string{naming.AnnotationInstanceID: id},
	})
	_, forWorker := f.notifications(t)
	assert.Equal(t, 1, forWorker)
	_, err := f.store.ClaimChangeRequest(t.Context(), dbgen.ClaimChangeRequestParams{LockedBy: "test", LeaseSeconds: 10})
	require.NoError(t, err, "the change request is due")
}

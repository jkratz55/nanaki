package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func TestAdopt(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	adoptAs := func(id, name, replaces string) (dbgen.Instance, error) {
		return db.InTx(t.Context(), o.store, func(tx *db.Tx) (dbgen.Instance, error) {
			return Adopt(t.Context(), tx, Adoptee{
				ID: id, Replaces: replaces, ClusterID: o.ClusterID, EnvironmentID: o.EnvironmentID, Namespace: "redis", Name: name,
				Engine: instancespec.EngineRedis,
			})
		})
	}
	adopt := func(name string) (dbgen.Instance, error) { return adoptAs(naming.NewID(), name, "") }
	row, err := adopt("new")
	require.NoError(t, err)
	assert.Equal(t, []any{true, "provisioning", KindRedisInstance}, []any{row.Managed, row.Status, row.ResourceKind})
	_, err = adopt("new")
	requireCode(t, err, problem.CodeNameTaken)

	// The Portal has known it by this ID, but did not manage it.
	dbtest.Execute(t, o.store, `UPDATE instances SET managed = false`)
	again, err := db.InTx(t.Context(), o.store, func(tx *db.Tx) (dbgen.Instance, error) {
		return Adopt(t.Context(), tx, Adoptee{
			ID: row.ID, ClusterID: o.ClusterID, EnvironmentID: o.EnvironmentID, Namespace: "redis", Name: "new", Engine: instancespec.EngineRedis,
		})
	})
	require.NoError(t, err)
	assert.Equal(t, []any{row.ID, true}, []any{again.ID, again.Managed})

	// What an Agent has reported under the name is about the new instance only if it has the ID.
	report := func(message *agentpb.Instance) {
		require.NoError(t, o.store.WithTx(t.Context(), func(tx *db.Tx) error {
			return NewRecorder(o.ClusterID, zaptest.NewLogger(t)).Update(t.Context(), tx, message)
		}))
	}
	id := naming.NewID()
	for name, tt := range map[string]struct {
		message *agentpb.Instance
		isOwn   bool
	}{
		"own":            {newOwnMessage(id, "own", agentpb.Phase_PHASE_READY), true},
		"without-id":     {newMessage(resource, "without-id", agentpb.Phase_PHASE_READY), false},
		"another-kind":   {newMessage(release, "another-kind", agentpb.Phase_PHASE_READY), false},
		"nothing-at-all": {nil, false},
	} {
		if tt.message != nil {
			report(tt.message)
		}
		row, err := adoptAs(id, name, "")
		require.NoError(t, err)
		assert.True(t, row.Managed)
		assert.Equal(t, []bool{tt.isOwn, tt.isOwn, tt.isOwn, tt.isOwn, tt.message != nil && !tt.isOwn}, []bool{
			row.Observed != nil, row.ObservedUID != nil, row.ObservedAt != nil, row.FirstReadyAt != nil, row.ForeignObserved != nil,
		}, name)
		dbtest.Execute(t, o.store, `DELETE FROM instances WHERE id = $1`, id)
	}

	// Another instance has taken the place of one that the Portal still knows.
	old, err := adopt("replaced")
	require.NoError(t, err)
	report(newOwnMessage(old.ID, "replaced", agentpb.Phase_PHASE_DEGRADED))
	successor := newOwnMessage(id, "replaced", agentpb.Phase_PHASE_READY)
	successor.Ref.Uid = "uid-of-the-successor"
	report(successor)
	_, err = adoptAs(id, "replaced", "")
	requireCode(t, err, problem.CodeNameTaken)
	row, err = adoptAs(id, "replaced", old.ID)
	require.NoError(t, err)
	assert.Equal(t, "uid-of-the-successor", *row.ObservedUID)
	assert.NotNil(t, row.FirstReadyAt)
}

func TestCheckFound(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	environment, err := o.store.GetEnvironment(t.Context(), o.EnvironmentID)
	require.NoError(t, err)
	check := func(spec instancespec.InstanceSpec, before *instancespec.InstanceSpec) (codes []instancespec.Code) {
		found, err := CheckFound(t.Context(), o.store.Queries, spec, before, environment)
		require.NoError(t, err)
		for _, problem := range found {
			codes = append(codes, problem.Code)
		}
		return codes
	}
	spec := instancespectest.RedisSpec()
	assert.Empty(t, check(spec, nil))
	assert.Empty(t, check(spec, &spec))
	moved := spec
	moved.Team, moved.CostCenter = "gone", "CC-0"
	unknown := []instancespec.Code{instancespec.CodeUnknownTeam, instancespec.CodeUnknownCostCenter}
	assert.ElementsMatch(t, unknown, check(moved, nil))
	assert.ElementsMatch(t, unknown, check(moved, &moved))
	assert.ElementsMatch(t, unknown, check(moved, &spec), "each is reported once")
}

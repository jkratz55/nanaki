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
	adopt := func(name string) (dbgen.Instance, error) {
		return db.InTx(t.Context(), o.store, func(tx *db.Tx) (dbgen.Instance, error) {
			return Adopt(t.Context(), tx, Adoptee{
				ID: naming.NewID(), ClusterID: o.ClusterID, EnvironmentID: o.EnvironmentID, Namespace: "redis", Name: name,
				Engine: instancespec.EngineRedis,
			})
		})
	}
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

	// What an Agent has reported under the name stays known only if it is the same thing.
	for kind, isKept := range map[agentpb.ResourceKind]bool{resource: true, release: false} {
		message := newMessage(kind, "seen-"+map[bool]string{true: "same", false: "other"}[isKept], agentpb.Phase_PHASE_READY)
		require.NoError(t, o.store.WithTx(t.Context(), func(tx *db.Tx) error {
			return NewRecorder(o.ClusterID, zaptest.NewLogger(t)).Update(t.Context(), tx, message)
		}))
		row, err := adopt(message.GetRef().GetName())
		require.NoError(t, err)
		assert.True(t, row.Managed)
		assert.Equal(t, isKept, len(row.Observed) > 0, kind)
		assert.Equal(t, isKept, row.ObservedUID != nil, kind)
	}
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

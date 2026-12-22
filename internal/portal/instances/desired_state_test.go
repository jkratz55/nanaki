package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func TestSetDesired(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	row := dbgen.Instance{}
	set := func(change func()) {
		require.NoError(t, o.store.WithTx(t.Context(), func(tx *db.Tx) error {
			change()
			return SetDesired(t.Context(), tx, &row, *row.DesiredSpec)
		}))
	}
	set(func() { row.DesiredSpec = new(instancespectest.DragonflySpec()) })
	assert.Equal(t, []any{"2.2.1", int32(8192), int32(2), int32(8), o.TeamID, o.CostCenterID},
		[]any{*row.Version, *row.MemoryMb, *row.Replicas, *row.Vcpus, *row.TeamID, *row.CostCenterID})
	set(func() { row.DesiredSpec.Team, row.DesiredSpec.CostCenter = "nobody", "nothing" })
	assert.Nil(t, row.TeamID)
	assert.Nil(t, row.CostCenterID)
}

func TestSaveDesired_DerivesTheStatus(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	submission, err := o.create(t, o.redis())
	require.NoError(t, err)
	dbtest.Execute(t, o.store, `UPDATE change_requests SET status = 'failed'`)
	save := func(change func(row *dbgen.Instance)) string {
		require.NoError(t, o.store.WithTx(t.Context(), func(tx *db.Tx) error {
			before, err := tx.LockInstance(t.Context(), submission.InstanceID)
			require.NoError(t, err)
			after := before
			change(&after)
			return SaveDesired(t.Context(), tx, before, after)
		}))
		return o.instance(t, submission.InstanceID).Status
	}
	assert.Equal(t, "rejected", save(func(*dbgen.Instance) {}))
	dbtest.Execute(t, o.store, `UPDATE change_requests SET status = 'merged'`)
	assert.Equal(t, "provisioning", save(func(*dbgen.Instance) {}))
	dbtest.Execute(t, o.store, `UPDATE instances SET observed_at = now()`)
	assert.Equal(t, "missing", save(func(row *dbgen.Instance) { row.GitPresent = true }))
	assert.True(t, o.instance(t, submission.InstanceID).GitPresent)
}

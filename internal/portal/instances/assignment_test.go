package instances

import (
	"testing"

	"github.com/oapi-codegen/nullable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func TestAssign(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := naming.NewID()
	dbtest.Execute(t, o.store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, observed)
		VALUES ($1, $2, 'legacy', 'old', 'redis', 'redis_ha_release', false, 'ready', $3)`, id, o.ClusterID,
		`{"labels": {"`+naming.LabelTeam+`": "payments"}}`)
	assign := func(in Assignment) error {
		return o.store.WithTx(t.Context(), func(tx *db.Tx) error { return Assign(t.Context(), tx, o.member, id, in) })
	}
	dbtest.Execute(t, o.store, `INSERT INTO teams (id, slug, name, active) VALUES ($1, 'orders', 'Orders', true), ($2, 'old', 'Old', false)`,
		o.MemberID, o.AdminID)

	require.NoError(t, assign(Assignment{TeamID: nullable.NewNullableWithValue(o.MemberID)}))
	row := o.instance(t, id)
	assert.Equal(t, []any{o.MemberID, "admin"}, []any{*row.TeamID, row.TeamSource})
	assert.Nil(t, row.CostCenterID)
	require.NoError(t, assign(Assignment{CostCenterID: nullable.NewNullableWithValue(o.CostCenterID)}))
	row = o.instance(t, id)
	assert.Equal(t, []any{o.MemberID, o.CostCenterID}, []any{*row.TeamID, *row.CostCenterID})
	require.NoError(t, assign(Assignment{TeamID: nullable.NewNullNullable[string]()}))
	row = o.instance(t, id)
	assert.Equal(t, []any{o.TeamID, "label"}, []any{*row.TeamID, row.TeamSource}, "the label decides again")
	require.NoError(t, assign(Assignment{}))
	assert.Equal(t, 3, o.audited(t, "instance.assign_team"))

	requireCode(t, assign(Assignment{TeamID: nullable.NewNullableWithValue(o.AdminID)}), problem.CodeInvalid, "teamId")
	requireCode(t, assign(Assignment{CostCenterID: nullable.NewNullableWithValue(o.AdminID)}), problem.CodeInvalid, "costCenterId")
	dbtest.Execute(t, o.store, `UPDATE instances SET status = 'deleted'`)
	requireCode(t, assign(Assignment{}), problem.CodeInvalidState)
	dbtest.Execute(t, o.store, `UPDATE instances SET status = 'ready', managed = true`)
	requireCode(t, assign(Assignment{}), problem.CodeInvalidState)
}

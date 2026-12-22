package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

var by = audit.Source{Actor: audit.System}

// commit runs a change in a transaction of its own.
func commit[T any](t *testing.T, store *db.Store, change func(tx *db.Tx) (T, error)) (T, error) {
	t.Helper()
	var result T
	err := store.WithTx(t.Context(), func(tx *db.Tx) (err error) {
		result, err = change(tx)
		return err
	})
	return result, err
}

func mustCommit[T any](t *testing.T, store *db.Store, change func(tx *db.Tx) (T, error)) T {
	t.Helper()
	result, err := commit(t, store, change)
	require.NoError(t, err)
	return result
}

// requireProblem checks the code of a problem, and the fields as "field code".
func requireProblem(t *testing.T, err error, code problem.Code, fields ...string) {
	t.Helper()
	var found *problem.Error
	require.ErrorAs(t, err, &found)
	assert.Equal(t, code, found.Code)
	got := []string(nil)
	for _, field := range found.Fields {
		got = append(got, field.Field+" "+string(field.Code))
	}
	assert.Equal(t, fields, got)
}

// execute changes the database behind the back of the code.
func execute(t *testing.T, store *db.Store, statement string, arguments ...any) {
	t.Helper()
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	_, err = connection.Exec(t.Context(), statement, arguments...)
	require.NoError(t, err)
}

// auditActions returns what the audit log contains, oldest first.
func auditActions(t *testing.T, store *db.Store) (actions []string) {
	t.Helper()
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	require.NoError(t, connection.QueryRow(t.Context(),
		`SELECT coalesce(array_agg(action ORDER BY id), '{}') FROM audit_log`).Scan(&actions))
	return actions
}

func TestUpdateCostCenter(t *testing.T) {
	store := dbtest.NewStore(t)
	create := func(in CostCenterInput) (dbgen.CostCenter, error) {
		return commit(t, store, func(tx *db.Tx) (dbgen.CostCenter, error) { return CreateCostCenter(t.Context(), tx, by, in) })
	}
	update := func(id string, in CostCenterInput) (dbgen.CostCenter, error) {
		return commit(t, store, func(tx *db.Tx) (dbgen.CostCenter, error) { return UpdateCostCenter(t.Context(), tx, by, id, in) })
	}
	created, err := create(CostCenterInput{Code: new("CC-1"), Name: new("One")})
	require.NoError(t, err)
	assert.True(t, created.Active)

	_, err = create(CostCenterInput{Code: new("CC-1"), Name: new("Another")})
	requireProblem(t, err, problem.CodeNameTaken)
	_, err = create(CostCenterInput{Code: new("-")})
	requireProblem(t, err, problem.CodeInvalid, "code invalid_value", "name required")

	updated, err := update(created.ID, CostCenterInput{Code: new("CC-1"), Active: new(false)})
	require.NoError(t, err)
	assert.False(t, updated.Active)
	assert.Equal(t, "One", updated.Name)
	_, err = update(created.ID, CostCenterInput{Active: new(false)})
	require.NoError(t, err)
	_, err = update(created.ID, CostCenterInput{Code: new("CC-2")})
	requireProblem(t, err, problem.CodeInvalid, "code "+string(instancespec.CodeImmutableField))
	_, err = update(naming.NewID(), CostCenterInput{})
	requireProblem(t, err, problem.CodeNotFound)

	assert.Equal(t, []string{"cost_center.create", "cost_center.update"}, auditActions(t, store), "only what changed something")
}

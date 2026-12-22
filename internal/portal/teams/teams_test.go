package teams

import (
	"testing"

	"github.com/oapi-codegen/nullable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

var by = audit.Source{Actor: audit.System}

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

func createTeam(t *testing.T, store *db.Store, in TeamInput) (team dbgen.Team, err error) {
	t.Helper()
	err = store.WithTx(t.Context(), func(tx *db.Tx) (err error) {
		team, err = CreateTeam(t.Context(), tx, by, in)
		return err
	})
	return team, err
}

func updateTeam(t *testing.T, store *db.Store, id string, in TeamInput) (team dbgen.Team, err error) {
	t.Helper()
	err = store.WithTx(t.Context(), func(tx *db.Tx) (err error) {
		team, err = UpdateTeam(t.Context(), tx, by, id, in)
		return err
	})
	return team, err
}

func TestUpdateTeam(t *testing.T) {
	store := dbtest.NewStore(t)
	costCenter := naming.NewID()
	execute(t, store, `INSERT INTO cost_centers (id, code, name) VALUES ($1, 'CC-1', 'One')`, costCenter)
	withCostCenter := nullable.NewNullableWithValue(costCenter)
	team, err := createTeam(t, store, TeamInput{Slug: new("payments"), Name: new("Payments"), DefaultCostCenterID: withCostCenter})
	require.NoError(t, err)
	assert.Equal(t, costCenter, *team.DefaultCostCenterID)

	_, err = createTeam(t, store, TeamInput{Slug: new("payments"), Name: new("Others")})
	requireProblem(t, err, problem.CodeNameTaken)
	_, err = createTeam(t, store, TeamInput{Slug: new("Pay ments"), DefaultCostCenterID: nullable.NewNullableWithValue(naming.NewID())})
	requireProblem(t, err, problem.CodeInvalid, "slug invalid_value", "name required", "defaultCostCenterId unknown_cost_center")

	execute(t, store, `UPDATE cost_centers SET active = false`)
	_, err = createTeam(t, store, TeamInput{Slug: new("b"), Name: new("B"), DefaultCostCenterID: withCostCenter})
	requireProblem(t, err, problem.CodeInvalid, "defaultCostCenterId unknown_cost_center")
	team, err = updateTeam(t, store, team.ID, TeamInput{Name: new("Pay"), DefaultCostCenterID: withCostCenter})
	require.NoError(t, err, "a retired cost center may stay")
	assert.Equal(t, "Pay", team.Name)
	team, err = updateTeam(t, store, team.ID, TeamInput{DefaultCostCenterID: nullable.NewNullNullable[string]()})
	require.NoError(t, err)
	assert.Nil(t, team.DefaultCostCenterID)

	_, err = updateTeam(t, store, team.ID, TeamInput{Slug: new("pay")})
	requireProblem(t, err, problem.CodeInvalid, "slug immutable_field")
	_, err = updateTeam(t, store, naming.NewID(), TeamInput{})
	requireProblem(t, err, problem.CodeNotFound)
}

func TestUpdateTeam_DeactivationNeedsAnEmptyTeam(t *testing.T) {
	store := dbtest.NewStore(t)
	team, err := createTeam(t, store, TeamInput{Slug: new("payments"), Name: new("Payments")})
	require.NoError(t, err)
	cluster := naming.NewID()
	execute(t, store, `INSERT INTO clusters (id, name, display_name) VALUES ($1, 'c', 'C')`, cluster)
	execute(t, store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, team_id)
		VALUES (gen_random_uuid(), $1, 'redis', 'a', 'redis', 'redis_instance', true, 'ready', $2)`, cluster, team.ID)

	_, err = updateTeam(t, store, team.ID, TeamInput{Active: new(false)})
	requireProblem(t, err, problem.CodeInvalidState)
	execute(t, store, `UPDATE instances SET status = 'deleted'`)
	team, err = updateTeam(t, store, team.ID, TeamInput{Active: new(false)})
	require.NoError(t, err)
	assert.False(t, team.Active)
	_, err = updateTeam(t, store, team.ID, TeamInput{Active: new(true)})
	require.NoError(t, err)
}

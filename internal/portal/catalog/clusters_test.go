package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// fixture is a cluster with an environment.
type fixture struct {
	store       *db.Store
	cluster     dbgen.Cluster
	environment dbgen.Environment
}

func newFixture(t *testing.T, store *db.Store) fixture {
	t.Helper()
	cluster := createCluster(t, store, "prod")
	environment, err := createEnvironment(t, store, EnvironmentInput{
		Name: new("prod"), DisplayName: new("Production"), ClusterID: &cluster.ID, Settings: []byte(`{}`),
	})
	require.NoError(t, err)
	return fixture{store: store, cluster: cluster, environment: environment}
}

func (f fixture) addRedis(t *testing.T, managed bool, status string) (id string) {
	t.Helper()
	id = naming.NewID()
	execute(t, f.store, `INSERT INTO instances (id, cluster_id, environment_id, namespace, name, engine, resource_kind, managed, status)
		VALUES ($1::uuid, $2, $3, 'redis', $1::uuid::text, 'redis', 'redis_instance', $4, $5)`, id, f.cluster.ID, f.environment.ID, managed, status)
	return id
}

func (f fixture) update(t *testing.T, in EnvironmentInput) (dbgen.Environment, error) {
	t.Helper()
	return commit(t, f.store, func(tx *db.Tx) (dbgen.Environment, error) {
		return UpdateEnvironment(t.Context(), tx, by, f.environment.ID, in)
	})
}

func createCluster(t *testing.T, store *db.Store, name string) dbgen.Cluster {
	t.Helper()
	return mustCommit(t, store, func(tx *db.Tx) (dbgen.Cluster, error) {
		return CreateCluster(t.Context(), tx, by, ClusterInput{Name: &name, DisplayName: &name})
	})
}

func TestUpdateCluster(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := createCluster(t, store, "one")
	create := func(in ClusterInput) error {
		_, err := commit(t, store, func(tx *db.Tx) (dbgen.Cluster, error) { return CreateCluster(t.Context(), tx, by, in) })
		return err
	}
	requireProblem(t, create(ClusterInput{Name: new("one"), DisplayName: new("x")}), problem.CodeNameTaken)
	requireProblem(t, create(ClusterInput{Name: new("../one")}), problem.CodeInvalid, "name invalid_value", "displayName required")

	updated := mustCommit(t, store, func(tx *db.Tx) (dbgen.Cluster, error) {
		return UpdateCluster(t.Context(), tx, by, cluster.ID, ClusterInput{Description: new("First")})
	})
	assert.Equal(t, "First", updated.Description)
	_, err := commit(t, store, func(tx *db.Tx) (dbgen.Cluster, error) {
		return UpdateCluster(t.Context(), tx, by, cluster.ID, ClusterInput{Name: new("two")})
	})
	requireProblem(t, err, problem.CodeInvalid, "name immutable_field")
}

func TestDeleteCluster(t *testing.T) {
	store := dbtest.NewStore(t)
	f := newFixture(t, store)
	remove := func(id string) error {
		return store.WithTx(t.Context(), func(tx *db.Tx) error { return DeleteCluster(t.Context(), tx, by, id) })
	}
	requireProblem(t, remove(f.cluster.ID), problem.CodeInvalidState)

	other := createCluster(t, store, "other")
	unmanaged := f.addRedis(t, false, "ready")
	execute(t, store, `UPDATE instances SET cluster_id = $1, environment_id = NULL`, other.ID)
	execute(t, store, `INSERT INTO operations (id, instance_id, cluster_id, kind, status, deadline)
		VALUES ($1, $2, $3, 'restart', 'succeeded', now())`, naming.NewID(), unmanaged, other.ID)
	_, err := commit(t, store, func(tx *db.Tx) (dbgen.ClusterToken, error) {
		row, _, err := CreateClusterToken(t.Context(), tx, by, other.ID, "Agent")
		return row, err
	})
	require.NoError(t, err)
	require.NoError(t, remove(other.ID), "with everything that has been found in it")
	requireProblem(t, remove(other.ID), problem.CodeNotFound)
}

func TestCreateCluster_IsAnnounced(t *testing.T) {
	store := dbtest.NewStore(t)
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	_, err = connection.Exec(t.Context(), `LISTEN nanaki_events`)
	require.NoError(t, err)

	cluster := createCluster(t, store, "one")

	notification, err := connection.WaitForNotification(t.Context())
	require.NoError(t, err)
	assert.JSONEq(t, `{"type": "cluster.updated", "id": "`+cluster.ID+`", "teamId": "", "clusterId": "`+cluster.ID+`"}`, notification.Payload)
}

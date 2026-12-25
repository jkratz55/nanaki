package catalog

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func createEnvironment(t *testing.T, store *db.Store, in EnvironmentInput) (dbgen.Environment, error) {
	t.Helper()
	return commit(t, store, func(tx *db.Tx) (dbgen.Environment, error) { return CreateEnvironment(t.Context(), tx, by, in) })
}

func TestCreateEnvironment_Validates(t *testing.T) {
	store := dbtest.NewStore(t)
	f := newFixture(t, store)
	assert.Equal(t, "redis", f.environment.Settings.Redis.Namespace, "the defaults")
	other := createCluster(t, store, "other")
	input := func(change func(in *EnvironmentInput)) EnvironmentInput {
		in := EnvironmentInput{Name: new("test"), DisplayName: new("Test"), ClusterID: &other.ID, Settings: []byte(`{}`)}
		change(&in)
		return in
	}
	for _, test := range []struct {
		change func(in *EnvironmentInput)
		code   problem.Code
		fields []string
	}{
		{func(in *EnvironmentInput) { in.ClusterID = &f.cluster.ID }, problem.CodeInvalidState, nil},
		{func(in *EnvironmentInput) { in.Name = new("prod") }, problem.CodeNameTaken, nil},
		{func(in *EnvironmentInput) { in.ClusterID = new(naming.NewID()) }, problem.CodeInvalid, []string{"clusterId unknown_cluster"}},
		{func(in *EnvironmentInput) { *in = EnvironmentInput{} }, problem.CodeInvalid,
			[]string{"settings required", "name invalid_value", "clusterId required", "displayName required"}},
		{func(in *EnvironmentInput) {
			in.Settings = []byte(`{"redis": {"maxMemoryPercent": 99, "storageFactor": -1}}`)
		},
			problem.CodeInvalid, []string{"settings.redis.storageFactor invalid_setting", "settings.redis.maxMemoryPercent invalid_setting"}},
		{func(in *EnvironmentInput) { in.Settings = []byte(`{"redis": {"storageClass": "a\u0000"}}`) },
			problem.CodeInvalid, []string{"settings invalid_setting"}},
		{func(in *EnvironmentInput) { in.Settings = []byte(`{"redys": {}}`) }, problem.CodeInvalid, []string{"settings invalid_setting"}},
		{func(in *EnvironmentInput) { in.Settings = []byte(`{}` + strings.Repeat(" ", maxSettingsBytes)) },
			problem.CodeInvalid, []string{"settings too_long"}},
		{func(in *EnvironmentInput) { in.SortOrder = new(1 << 40) }, problem.CodeInvalid, []string{"sortOrder invalid_value"}},
	} {
		_, err := createEnvironment(t, store, input(test.change))
		requireProblem(t, err, test.code, test.fields...)
	}
	_, err := createEnvironment(t, store, input(func(in *EnvironmentInput) { in.Settings = []byte(`{"production": true}`) }))
	require.NoError(t, err)
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	var logged string
	require.NoError(t, connection.QueryRow(t.Context(),
		`SELECT details->'settings.production' FROM audit_log ORDER BY id DESC LIMIT 1`).Scan(&logged))
	assert.Contains(t, logged, "true", "what differs from the defaults")
}

func TestCreateEnvironment_AdoptsWhatIsInTheCluster(t *testing.T) {
	store := dbtest.NewStore(t)
	f := newFixture(t, store)
	f.cluster = createCluster(t, store, "other")
	id := naming.NewID()
	execute(t, store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status)
		VALUES ($1::uuid, $2, 'legacy', 'a', 'redis', 'redis_ha_release', false, 'ready')`, id, f.cluster.ID)
	environment, err := createEnvironment(t, store, EnvironmentInput{
		Name: new("test"), DisplayName: new("Test"), ClusterID: &f.cluster.ID, Settings: []byte(`{}`),
	})
	require.NoError(t, err)
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	var environmentID string
	require.NoError(t, connection.QueryRow(t.Context(), `SELECT environment_id::text FROM instances WHERE id = $1`, id).Scan(&environmentID))
	assert.Equal(t, environment.ID, environmentID)
}

func TestUpdateEnvironment(t *testing.T) {
	store := dbtest.NewStore(t)
	f := newFixture(t, store)

	updated, err := f.update(t, EnvironmentInput{Active: new(false), Settings: []byte(`{"production": true}`)})
	require.NoError(t, err)
	assert.False(t, updated.Active)
	assert.True(t, updated.Settings.Production)
	updated, err = f.update(t, EnvironmentInput{SortOrder: new(3)})
	require.NoError(t, err)
	assert.True(t, updated.Settings.Production, "settings that are not mentioned stay")
	updated, err = f.update(t, EnvironmentInput{Settings: []byte(`{}`)})
	require.NoError(t, err)
	assert.False(t, updated.Settings.Production, "settings are replaced as a whole")

	_, err = f.update(t, EnvironmentInput{Name: new("other"), ClusterID: new(naming.NewID())})
	requireProblem(t, err, problem.CodeInvalid, "name immutable_field", "clusterId immutable_field")
}

// Names are only unique within an environment, so two with the same vault and prefix would
// overwrite the passwords of each other's instances.
func TestCheckKeyVault_KeepsSecretsApart(t *testing.T) {
	store := dbtest.NewStore(t)
	f := newFixture(t, store)
	vault := func(name, prefix string) []byte {
		return []byte(`{"keyVault": {"vaultUrl": "https://` + name + `.vault.azure.net", "secretNamePrefix": "` + prefix + `"}}`)
	}
	_, err := f.update(t, EnvironmentInput{Settings: vault("kv-shared", "nanaki-")})
	require.NoError(t, err)
	_, err = f.update(t, EnvironmentInput{Settings: vault("kv-shared", "nanaki-prod-")})
	require.NoError(t, err, "its own prefix is no obstacle")
	other := createCluster(t, store, "other")
	create := func(settings []byte) (dbgen.Environment, error) {
		return createEnvironment(t, store, EnvironmentInput{Name: new("test"), DisplayName: new("Test"), ClusterID: &other.ID, Settings: settings})
	}
	const field = "settings.keyVault.secretNamePrefix invalid_setting"
	for _, settings := range [][]byte{
		vault("kv-shared", "nanaki-prod-"), vault("KV-Shared", "Nanaki-Prod-"),
		vault("kv-shared", "nanaki-"),        // The instance prod-orders would have the secret of orders.
		vault("kv-shared", "nanaki-prod-x-"), // and the other way round
	} {
		_, err := create(settings)
		requireProblem(t, err, problem.CodeInvalid, field)
	}
	f.environment, err = create(vault("kv-shared", "nanaki-test-"))
	require.NoError(t, err)
	_, err = f.update(t, EnvironmentInput{Settings: vault("kv-shared", "nanaki-prod-")})
	requireProblem(t, err, problem.CodeInvalid, field)
	_, err = f.update(t, EnvironmentInput{Settings: vault("kv-another", "nanaki-prod-")})
	require.NoError(t, err)
}

func TestUpdateEnvironment_NamespaceOfAnEngineInUse(t *testing.T) {
	store := dbtest.NewStore(t)
	f := newFixture(t, store)
	f.addRedis(t, false, "ready")
	f.addRedis(t, true, "deleted")
	namespaces := func(redis, dragonfly string) error {
		_, err := f.update(t, EnvironmentInput{
			Settings: []byte(`{"redis": {"namespace": "` + redis + `"}, "dragonfly": {"namespace": "` + dragonfly + `"}}`),
		})
		return err
	}
	require.NoError(t, namespaces("redis-1", "dragonfly"))
	f.addRedis(t, true, "provisioning")
	requireProblem(t, namespaces("redis-2", "dragonfly"), problem.CodeInvalidState)
	require.NoError(t, namespaces("redis-1", "dragonfly-1"), "the other engine has no instances")
	execute(t, store, `UPDATE environments SET settings = jsonb_set(settings, '{redis,namespace}', '"redis-2"')`)
	require.NoError(t, namespaces("redis", "dragonfly-1"), "that is where they are")
}

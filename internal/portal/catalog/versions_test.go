package catalog

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func createVersion(t *testing.T, store *db.Store, in VersionInput) (dbgen.Version, error) {
	t.Helper()
	return commit(t, store, func(tx *db.Tx) (dbgen.Version, error) { return CreateVersion(t.Context(), tx, by, in) })
}

func updateVersion(t *testing.T, store *db.Store, id string, in VersionInput) (dbgen.Version, error) {
	t.Helper()
	return commit(t, store, func(tx *db.Tx) (dbgen.Version, error) { return UpdateVersion(t.Context(), tx, by, id, in) })
}

func redisVersion(version string) VersionInput {
	return VersionInput{Engine: new(instancespec.EngineRedis), Version: &version, Image: new("redis:" + version)}
}

// defaults returns the default versions by engine.
func defaults(t *testing.T, store *db.Store) map[instancespec.Engine][]string {
	t.Helper()
	rows, err := store.ListVersions(t.Context())
	require.NoError(t, err)
	result := map[instancespec.Engine][]string{}
	for _, row := range rows {
		if row.IsDefault {
			result[row.Engine] = append(result[row.Engine], row.Version)
		}
	}
	return result
}

func TestCreateVersion_Validates(t *testing.T) {
	store := dbtest.NewStore(t)
	_, err := createVersion(t, store, VersionInput{Engine: new(instancespec.Engine("mysql"))})
	requireProblem(t, err, problem.CodeInvalid, "engine unknown_engine", "version invalid_value", "image invalid_value")
	for _, version := range []string{"8", "8.1", "v8.1.0", "08.1.0", "8.1.0+build", ""} {
		_, err := createVersion(t, store, redisVersion(version))
		assert.Error(t, err, version)
	}
	for _, image := range []string{"redis", "redis@sha256:abc", "localhost:5000/redis", "redis:8 "} {
		in := redisVersion("8.99.0")
		in.Image = &image
		_, err := createVersion(t, store, in)
		requireProblem(t, err, problem.CodeInvalid, "image invalid_value")
	}
	_, err = createVersion(t, store, redisVersion("8.12.2"))
	requireProblem(t, err, problem.CodeNameTaken)
	_, err = createVersion(t, store, redisVersion("8.99.0-rc.1"))
	require.NoError(t, err)
}

func TestUpdateVersion_OneDefaultPerEngine(t *testing.T) {
	store := dbtest.NewStore(t)
	in := redisVersion("8.99.0")
	in.IsDefault = new(true)
	created, err := createVersion(t, store, in)
	require.NoError(t, err)
	want := map[instancespec.Engine][]string{instancespec.EngineRedis: {"8.99.0"}, instancespec.EngineDragonfly: {"2.2.1"}}
	assert.Equal(t, want, defaults(t, store))

	_, err = updateVersion(t, store, created.ID, VersionInput{Status: new(instancespec.StatusDeprecated)})
	requireProblem(t, err, problem.CodeInvalid, "isDefault invalid_value")

	other, err := store.FindVersion(t.Context(), dbgen.FindVersionParams{Engine: instancespec.EngineRedis, Version: "8.10.5"})
	require.NoError(t, err)
	_, err = updateVersion(t, store, other.ID, VersionInput{IsDefault: new(true)})
	require.NoError(t, err)
	want[instancespec.EngineRedis] = []string{"8.10.5"}
	assert.Equal(t, want, defaults(t, store))
}

func TestCreateVersion_DefaultsAtTheSameTime(t *testing.T) {
	store := dbtest.NewStore(t)
	var requests sync.WaitGroup
	for _, version := range []string{"8.90.0", "8.91.0", "8.92.0", "8.93.0"} {
		requests.Go(func() {
			in := redisVersion(version)
			in.IsDefault = new(true)
			assert.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
				_, err := CreateVersion(t.Context(), tx, by, in)
				return err
			}))
		})
	}
	requests.Wait()
	assert.Len(t, defaults(t, store)[instancespec.EngineRedis], 1)
}

func TestUpdateVersion_ImageOfAVersionInUse(t *testing.T) {
	store := dbtest.NewStore(t)
	f := newFixture(t, store)
	version, err := store.FindVersion(t.Context(), dbgen.FindVersionParams{Engine: instancespec.EngineRedis, Version: "8.12.2"})
	require.NoError(t, err)
	image := func(name string) error {
		_, err := updateVersion(t, store, version.ID, VersionInput{Image: &name})
		return err
	}
	require.NoError(t, image("mirror/redis:1"))

	instance := f.addRedis(t, true, "ready")
	execute(t, store, `UPDATE instances SET version = '8.12.2'`)
	requireProblem(t, image("mirror/redis:2"), problem.CodeInvalid, "image immutable_field")
	require.NoError(t, image("mirror/redis:1"), "the same value is fine")
	execute(t, store, `UPDATE instances SET managed = false`)
	require.NoError(t, image("mirror/redis:3"), "Nanaki does not render that instance")
	execute(t, store, `UPDATE instances SET managed = true, status = 'deleted'`)
	require.NoError(t, image("mirror/redis:4"))

	execute(t, store, `UPDATE instances SET status = 'ready', version = '8.10.5'`)
	execute(t, store, `INSERT INTO change_requests (id, instance_id, type, status, merge_policy, spec_after)
		VALUES ($1, $2, 'update', 'awaiting_approval', 'auto', '{"engine": "redis", "version": "8.12.2"}')`, naming.NewID(), instance)
	requireProblem(t, image("mirror/redis:5"), problem.CodeInvalid, "image immutable_field")
	execute(t, store, `UPDATE change_requests SET status = 'declined'`)
	require.NoError(t, image("mirror/redis:6"))
}

func TestSortVersions(t *testing.T) {
	versions := []dbgen.Version{
		{Engine: "redis", Version: "8.9.0"}, {Engine: "dragonfly", Version: "2.0.0"}, {Engine: "redis", Version: "8.10.0"},
		{Engine: "redis", Version: "8.10.0-rc.1"},
	}
	SortVersions(versions)
	var got []string
	for _, version := range versions {
		got = append(got, version.Version)
	}
	assert.Equal(t, []string{"2.0.0", "8.10.0", "8.10.0-rc.1", "8.9.0"}, got)
}

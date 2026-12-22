package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func TestNewInstance_Spec(t *testing.T) {
	settings := instancespec.DefaultEnvironmentSettings()
	in := NewInstance{
		Engine: instancespec.EngineDragonfly, Name: "session-store", Version: "2.2.1", MemoryMb: 8192, Replicas: 2,
		Config: map[string]string{"cache_mode": "true"}, Dragonfly: &NewDragonfly{Shards: 4, Snapshot: &NewSnapshot{Cron: "0 */6 * * *"}},
	}
	assert.Equal(t, instancespectest.DragonflySpec(), in.spec("dev", "payments", "CC-4411", settings))

	in.Dragonfly.Snapshot.StorageGb, in.Dragonfly.TieringStorageGb, in.Config = new(50), new(100), map[string]string{}
	spec := in.spec("dev", "payments", "CC-4411", settings)
	assert.Equal(t, 50, spec.Dragonfly.Snapshot.StorageGb)
	assert.Equal(t, 100, spec.Dragonfly.Tiering.StorageGb)
	assert.Nil(t, spec.Config, "this is how it is read from Git")

	in.Dragonfly = nil
	assert.Nil(t, in.spec("dev", "payments", "CC-4411", settings).Dragonfly, "for validation to find")
}

func TestChange_Apply(t *testing.T) {
	settings := instancespec.DefaultEnvironmentSettings()
	before := instancespectest.DragonflySpec()
	after, problems := Change{Dragonfly: &DragonflyChange{SnapshotCron: new("")}}.apply(before, settings)
	assert.Empty(t, problems)
	assert.Empty(t, after.Dragonfly.Snapshot.Cron)
	assert.Equal(t, instancespectest.DragonflySpec(), before, "the original is not touched")

	before.Dragonfly.Snapshot = nil
	_, problems = Change{Dragonfly: &DragonflyChange{SnapshotCron: new("0 0 * * *")}}.apply(before, settings)
	require.Len(t, problems, 1)
	assert.Equal(t, "dragonfly.snapshotCron", problems[0].Field)

	redis := instancespectest.RedisSpec()
	redis.Redis.StorageGb = 5
	same, _ := Change{MemoryMb: &redis.MemoryMb}.apply(redis, settings)
	assert.Equal(t, redis, same, "storage changes only together with memory")
}

func TestInRequest(t *testing.T) {
	problems := func() []instancespec.FieldError {
		return []instancespec.FieldError{{Field: "team"}, {Field: "dragonfly.snapshot.storageGb"}, {Field: "memoryMb"}}
	}
	fields := func(isChange bool) (names []string) {
		for _, found := range inRequest(problems(), isChange) {
			names = append(names, found.Field)
		}
		return names
	}
	assert.Equal(t, []string{"teamId", "dragonfly.snapshot.storageGb", "memoryMb"}, fields(false))
	assert.Equal(t, []string{"teamId", "memoryMb", "memoryMb"}, fields(true))
}

func TestETag(t *testing.T) {
	spec := instancespectest.RedisSpec()
	etag, err := ETag(spec)
	require.NoError(t, err)
	assert.Regexp(t, `^"[0-9a-f]{64}"$`, etag)
	require.NoError(t, checkETag(etag, spec))
	spec.MemoryMb++
	requireCode(t, checkETag(etag, spec), problem.CodePreconditionFailed)
	requireCode(t, checkETag("", spec), problem.CodePreconditionRequired)
}

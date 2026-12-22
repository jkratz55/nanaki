package db

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

func TestMigrator_Apply_IsIdempotent(t *testing.T) {
	store := newStore(t)
	migrator := NewMigrator(store, zaptest.NewLogger(t))

	pending, err := migrator.Pending(t.Context())
	require.NoError(t, err)
	assert.True(t, pending)

	require.NoError(t, migrator.Apply(t.Context()))
	versions := read[int](t, store, "SELECT count(*) FROM versions")
	require.NoError(t, migrator.Apply(t.Context()))

	pending, err = migrator.Pending(t.Context())
	require.NoError(t, err)
	assert.False(t, pending)
	assert.Equal(t, versions, read[int](t, store, "SELECT count(*) FROM versions"), "seeds are inserted once")
	assert.Zero(t, heldLocks(t, store))
	assert.Zero(t, store.pool.Stat().AcquiredConns(), "every connection is returned")
}

func TestMigrator_Apply_WaitsForAnotherReplica(t *testing.T) {
	store := newStore(t)
	migrator := NewMigrator(store, zaptest.NewLogger(t))
	unlock, err := NewLocker(store).Lock(t.Context(), "migrate") // As another replica does.
	require.NoError(t, err)

	impatient, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, migrator.Apply(impatient), context.DeadlineExceeded)
	assert.False(t, read[bool](t, store, "SELECT to_regclass('users') IS NOT NULL"), "nothing was touched")

	require.NoError(t, unlock())
	require.NoError(t, migrator.Apply(t.Context()))
}

func TestMigrator_Apply_ByReplicasThatStartTogether(t *testing.T) {
	first := newStore(t)
	second, err := Open(t.Context(), Options{URL: secretURL(first), MaxConns: 4})
	require.NoError(t, err)
	t.Cleanup(second.Close)

	var group sync.WaitGroup
	results := make([]error, 2)
	for i, store := range []*Store{first, second} {
		group.Go(func() { results[i] = NewMigrator(store, zaptest.NewLogger(t)).Apply(t.Context()) })
	}
	group.Wait()

	assert.NoError(t, errors.Join(results...))
}

// During an upgrade, and after a rollback, the database is ahead of the Portal.
func TestMigrator_AcceptsTheSchemaOfANewerPortal(t *testing.T) {
	store := newMigratedStore(t)
	require.NoError(t, execute(t, store, "INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, true)"))
	migrator := NewMigrator(store, zaptest.NewLogger(t))

	pending, err := migrator.Pending(t.Context())

	require.NoError(t, err)
	assert.False(t, pending)
	assert.NoError(t, migrator.Apply(t.Context()))
}

func TestMigrator_SeedsUsableConfigKeys(t *testing.T) {
	store := newMigratedStore(t)
	type seed struct {
		Engine     instancespec.Engine
		Key        string
		ValueType  instancespec.ValueType
		EnumValues []string
		MinValue   *int64
		MaxValue   *int64
		Pattern    *string
		Status     instancespec.Status
	}
	rows, err := store.pool.Query(t.Context(),
		"SELECT engine, key, value_type, enum_values, min_value, max_value, pattern, status FROM config_keys")
	require.NoError(t, err)
	seeds, err := pgx.CollectRows(rows, pgx.RowToStructByPos[seed])
	require.NoError(t, err)
	require.Len(t, seeds, 16)

	examples := map[string]string{
		"redis/maxmemory-policy": "allkeys-lru", "redis/timeout": "0", "redis/tcp-keepalive": "300",
		"redis/maxclients": "10000", "redis/notify-keyspace-events": "KEg$lshzxetdmnA", "redis/slowlog-log-slower-than": "-1",
		"redis/slowlog-max-len": "128", "redis/latency-monitor-threshold": "100", "redis/appendonly": "yes",
		"redis/appendfsync": "everysec", "redis/activedefrag": "no", "redis/lazyfree-lazy-eviction": "yes",
		"dragonfly/cache_mode": "true", "dragonfly/slowlog_log_slower_than": "10000", "dragonfly/slowlog_max_len": "20",
		"dragonfly/latency_tracking": "false",
	}
	for _, s := range seeds {
		name := string(s.Engine) + "/" + s.Key
		require.Contains(t, examples, name)
		assert.NoError(t, instancespec.CheckConfigKey(s.Engine, s.Key), name)
		assert.Equal(t, instancespec.StatusActive, s.Status, name)
		key := instancespec.ConfigKey{Key: s.Key, Type: s.ValueType, EnumValues: s.EnumValues, Min: s.MinValue, Max: s.MaxValue}
		if s.Pattern != nil {
			key.Pattern = *s.Pattern
		}
		assert.NoError(t, key.Accepts(examples[name]), name)
		assert.Error(t, key.Accepts("not a value!"), name)
	}
}

func TestMigrator_SeedsOneDefaultVersionPerEngine(t *testing.T) {
	store := newMigratedStore(t)

	assert.Equal(t, "8.12.2", read[string](t, store, "SELECT version FROM versions WHERE engine = 'redis' AND is_default"))
	assert.Equal(t, "2.2.1", read[string](t, store, "SELECT version FROM versions WHERE engine = 'dragonfly' AND is_default"))
	assert.Equal(t, []string{"2.2.1"},
		read[[]string](t, store, "SELECT array_agg(version) FROM versions WHERE counts_toward_vcpu_limit"))
}

func TestMigrator_SchemaRefusesConflictingRows(t *testing.T) {
	store := newMigratedStore(t)
	cluster := naming.NewID()
	require.NoError(t, execute(t, store,
		"INSERT INTO clusters (id, name, display_name) VALUES ($1, 'dev', 'Development')", cluster))
	instance := func(namespace, name, status string, managed bool) (string, error) {
		id := naming.NewID()
		return id, execute(t, store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status)
			VALUES ($1, $2, $3, $4, 'redis', 'redis_instance', $5, $6)`, id, cluster, namespace, name, managed, status)
	}
	live, err := instance("redis", "orders", "ready", true)
	require.NoError(t, err)
	change := func(status string) error {
		return execute(t, store, `INSERT INTO change_requests (id, instance_id, type, status, merge_policy)
			VALUES ($1, $2, 'update', $3, 'auto')`, naming.NewID(), live, status)
	}
	operation := func(kind, status string) error {
		return execute(t, store, `INSERT INTO operations (id, instance_id, cluster_id, kind, status, deadline)
			VALUES ($1, $2, $3, $4, $5, now())`, naming.NewID(), live, cluster, kind, status)
	}

	t.Run("instance names", func(t *testing.T) {
		_, err := instance("redis", "orders", "ready", false)
		requireConflict(t, err, "instances_live_name_idx")
		_, err = instance("dragonfly", "orders", "ready", true)
		requireConflict(t, err, "instances_managed_name_idx")
		_, err = instance("other", "orders", "ready", false)
		require.NoError(t, err, "unmanaged instances only need a name of their own in the namespace")
		for _, status := range []string{"deleted", "rejected"} {
			_, err = instance("redis", "orders", status, true)
			require.NoError(t, err, "%s instances free their name", status)
		}
	})
	t.Run("one change request waiting to be merged", func(t *testing.T) {
		require.NoError(t, change("pending"))
		requireConflict(t, change("awaiting_approval"), "change_requests_one_open_per_instance")
		require.NoError(t, change("merged"))
	})
	t.Run("one changing operation in flight", func(t *testing.T) {
		require.NoError(t, operation("restart", "running"))
		requireConflict(t, operation("flush", "queued"), "operations_one_mutating_per_instance")
		require.NoError(t, operation("diagnostic", "queued"))
		require.NoError(t, operation("flush", "succeeded"))
	})
}

func requireConflict(t *testing.T, err error, constraint string) {
	t.Helper()
	var conflict *pgconn.PgError
	require.ErrorAs(t, err, &conflict)
	require.Equal(t, constraint, conflict.ConstraintName)
}

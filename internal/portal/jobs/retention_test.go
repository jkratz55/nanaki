package jobs

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

const day = 24 * time.Hour

func TestNewRetention_DeletesOnlyOldHistory(t *testing.T) {
	store := dbtest.NewStore(t)
	conn, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = conn.Close(t.Context()) }()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	cluster := naming.NewID()
	exec := func(sql string, arguments ...any) {
		t.Helper()
		_, err := conn.Exec(t.Context(), sql, arguments...)
		require.NoError(t, err)
	}
	instance := func(name, status string, deletedAt *time.Time) string {
		id := naming.NewID()
		exec(`INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, deleted_at, updated_at)
			VALUES ($1, $2, 'redis', $3, 'redis', 'redis_instance', true, $4, $5, $6)`,
			id, cluster, name, status, deletedAt, now.Add(-400*day))
		return id
	}
	operation := func(instance, kind, status string, age time.Duration) {
		exec(`INSERT INTO operations (id, instance_id, cluster_id, kind, status, deadline, created_at, error_message)
			VALUES ($1, $2, $3, $4, $5, now(), $6, $4)`, naming.NewID(), instance, cluster, kind, status, now.Add(-age))
	}
	ago := func(age time.Duration) *time.Time { at := now.Add(-age); return &at }

	exec("INSERT INTO clusters (id, name, display_name) VALUES ($1, 'dev', 'Development')", cluster)
	live := instance("live", "ready", nil)
	operation(live, "restart", "succeeded", 91*day) // old
	operation(live, "diagnostic", "queued", 91*day) // old, but not finished
	operation(live, "flush", "failed", 89*day)
	// Nothing about this instance is old enough by itself, except the instance.
	old := instance("old", "deleted", ago(366*day))
	operation(old, "reveal_credentials", "succeeded", day)
	exec(`INSERT INTO change_requests (id, instance_id, type, status, merge_policy) VALUES ($1, $2, 'delete', 'applied', 'auto')`,
		naming.NewID(), old)
	instance("recent", "deleted", ago(364*day))
	instance("rejected", "rejected", nil) // has no deletion time
	for _, entry := range []struct {
		action string
		age    time.Duration
	}{{"old", 366 * day}, {"recent", 364 * day}} {
		exec(`INSERT INTO audit_log (id, at, actor_email, action, target_type, instance_id, outcome)
			VALUES ($1, $2, 'system', $3, 'instance', $4, 'success')`, naming.NewID(), now.Add(-entry.age), entry.action, old)
	}

	job := NewRetention(store, config.Default().Retention, clock.NewFake(now), zaptest.NewLogger(t))
	require.NoError(t, job.Run(t.Context()))

	names := func(sql string) []string {
		rows, err := conn.Query(t.Context(), sql)
		require.NoError(t, err)
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(t, err)
		return names
	}
	assert.True(t, job.Singleton)
	assert.Equal(t, []string{"live", "recent"}, names("SELECT name FROM instances ORDER BY name"))
	assert.Equal(t, []string{"diagnostic", "flush"}, names("SELECT kind FROM operations ORDER BY kind"))
	assert.Empty(t, names("SELECT id::text FROM change_requests"))
	assert.Equal(t, []string{"recent"}, names("SELECT action FROM audit_log"), "audit entries outlive their instance")
}

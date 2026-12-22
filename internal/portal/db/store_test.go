package db

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/postgrestest"
)

// newStore returns a Store on an empty database.
func newStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(t.Context(), Options{
		URL: secret.New(postgrestest.NewDatabase(t)), MaxConns: 4, ApplicationName: "test",
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		if t.Failed() {
			return // The test may have kept a connection, for which Close would wait forever.
		}
		store.Close()
	})
	return store
}

// secretURL returns the URL that store was opened with.
func secretURL(store *Store) secret.Value {
	return secret.New(store.pool.Config().ConnString())
}

// newMigratedStore returns a Store on a database with the current schema.
func newMigratedStore(t *testing.T) *Store {
	t.Helper()
	store := newStore(t)
	require.NoError(t, NewMigrator(store, zaptest.NewLogger(t)).Apply(t.Context()))
	return store
}

// execute runs SQL that tests need but the Portal does not.
func execute(t *testing.T, store *Store, sql string, arguments ...any) error {
	t.Helper()
	_, err := store.pool.Exec(t.Context(), sql, arguments...)
	return err
}

// read returns the single value that sql selects.
func read[T any](t *testing.T, store *Store, sql string, arguments ...any) T {
	t.Helper()
	var value T
	require.NoError(t, store.pool.QueryRow(t.Context(), sql, arguments...).Scan(&value))
	return value
}

func TestOpen_ReportsWhatIsWrongWithoutThePassword(t *testing.T) {
	tests := []struct {
		name, url string
	}{
		{"malformed", "postgres://nanaki:s3cr3t@db:port/nanaki"},
		{"not a URL", "nanaki s3cr3t"},
		{"nobody listens", "postgres://nanaki:s3cr3t@127.0.0.1:1/nanaki"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Open(t.Context(), Options{URL: secret.New(tt.url), MaxConns: 1})
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "s3cr3t")
		})
	}
}

func TestStore_ReadsTimesInUTC(t *testing.T) {
	store := newStore(t)

	got := read[time.Time](t, store, "SELECT '2026-12-22T10:00:00+02:00'::timestamptz")

	assert.Equal(t, time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC), got)
	assert.Equal(t, "test", read[string](t, store, "SELECT current_setting('application_name')"))
}

func TestStore_WithTx(t *testing.T) {
	store := newStore(t)
	require.NoError(t, execute(t, store, "CREATE TABLE audit_log (at timestamptz)"))
	count := func() int { return read[int](t, store, "SELECT count(*) FROM audit_log") }
	reset := func() {
		require.NoError(t, execute(t, store, "TRUNCATE audit_log"))
		require.NoError(t, execute(t, store, "INSERT INTO audit_log VALUES ('2020-01-01')"))
	}
	deleteAll := func(tx *Tx) {
		deleted, err := tx.DeleteAuditEntries(t.Context(), time.Now())
		require.NoError(t, err)
		require.EqualValues(t, 1, deleted)
	}

	reset()
	require.NoError(t, store.WithTx(t.Context(), func(tx *Tx) error {
		deleteAll(tx)
		assert.Equal(t, 1, count(), "others do not see the change yet")
		return nil
	}))
	assert.Zero(t, count(), "committed")

	reset()
	refused := errors.New("refused")
	assert.ErrorIs(t, store.WithTx(t.Context(), func(tx *Tx) error { deleteAll(tx); return refused }), refused)
	assert.Equal(t, 1, count(), "rolled back after an error")

	assert.Panics(t, func() {
		_ = store.WithTx(t.Context(), func(tx *Tx) error { deleteAll(tx); panic("mistake") })
	})
	assert.Equal(t, 1, count(), "rolled back after a panic")
	assert.Zero(t, store.pool.Stat().AcquiredConns(), "every connection is returned")
}

func TestStore_ConnectIsOutsideThePool(t *testing.T) {
	store := newStore(t)

	conn, err := store.Connect(t.Context())

	require.NoError(t, err)
	defer func() { require.NoError(t, conn.Close(t.Context())) }()
	require.NoError(t, conn.Ping(t.Context()))
	assert.Zero(t, store.pool.Stat().AcquiredConns())
}

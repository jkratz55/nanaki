package db

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/postgrestest"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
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

// Otherwise PostgreSQL would keep the locks of a Portal that has disappeared for hours.
func TestOpen_NoticesThatTheOtherEndIsGone(t *testing.T) {
	store := newStore(t)
	for name, want := range map[string]string{
		"tcp_keepalives_idle": "15", "tcp_keepalives_interval": "5", "tcp_keepalives_count": "3", "tcp_user_timeout": "30000",
		"idle_in_transaction_session_timeout": "2min",
	} {
		var got string
		require.NoError(t, store.pool.QueryRow(t.Context(), "SHOW "+name).Scan(&got))
		assert.Equal(t, want, got, name)
	}
}

func TestOpen_LimitsHowLongConnectingTakes(t *testing.T) {
	address := postgrestest.NewDatabase(t)
	for suffix, want := range map[string]time.Duration{"": connectTimeout, "connect_timeout=3": 3 * time.Second} {
		separator := "?"
		if strings.Contains(address, "?") {
			separator = "&"
		}
		store, err := Open(t.Context(), Options{URL: secret.New(address + separator + suffix), MaxConns: 1})
		require.NoError(t, err)
		assert.Equal(t, want, store.pool.Config().ConnConfig.ConnectTimeout)
		store.pool.Close()
	}
}

// A host that disappears while connections are being opened must not take all places in the pool
// for longer than it is away.
func TestOpen_RecoversFromADatabaseThatWasSilent(t *testing.T) {
	proxy := startProxy(t, postgrestest.NewDatabase(t))
	store, err := Open(t.Context(), Options{URL: secret.New(proxy.url), MaxConns: 2})
	require.NoError(t, err)
	t.Cleanup(store.pool.Close)
	store.pool.Reset()
	require.Eventually(t, func() bool { return store.pool.Stat().TotalConns() == 0 }, 5*time.Second, 10*time.Millisecond)

	proxy.swallows.Store(true)
	for range 3 {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		require.Error(t, store.Ping(ctx))
		cancel()
	}
	assert.EqualValues(t, 2, store.pool.Stat().TotalConns(), "attempts take all places")
	proxy.swallows.Store(false)
	ctx, cancel := context.WithTimeout(t.Context(), pingTimeout+5*time.Second)
	defer cancel()
	assert.NoError(t, store.Ping(ctx))
}

// proxy is between the store and the database.
type proxy struct {
	url string
	// swallows makes connections lose serverSettings, so that no answer comes.
	swallows atomic.Bool
}

func startProxy(t *testing.T, database string) *proxy {
	t.Helper()
	address, err := url.Parse(database)
	require.NoError(t, err)
	target := address.Host
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	address.Host = listener.Addr().String()
	p := &proxy{url: address.String()}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return // The test is over.
			}
			go p.pass(client, target)
		}
	}()
	return p
}

func (p *proxy) pass(client net.Conn, target string) {
	defer func() { _ = client.Close() }()
	server, err := net.Dial("tcp", target) //nolint:noctx // It ends with the client.
	if err != nil {
		return
	}
	go func() { _, _ = io.Copy(client, server) }()
	defer func() { _ = server.Close() }()
	buffer := make([]byte, 64*1024)
	for {
		n, err := client.Read(buffer)
		if err != nil {
			return
		}
		if p.swallows.Load() && bytes.Contains(buffer[:n], []byte("set_config")) {
			continue
		}
		if _, err := server.Write(buffer[:n]); err != nil {
			return
		}
	}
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

func TestStore_WithSnapshot(t *testing.T) {
	store := newMigratedStore(t)
	require.NoError(t, store.WithSnapshot(t.Context(), func(queries *dbgen.Queries) error {
		before, err := queries.ListVersions(t.Context())
		require.NoError(t, err)
		require.NoError(t, execute(t, store, "UPDATE versions SET notes = 'changed'"))
		after, err := queries.ListVersions(t.Context())
		require.NoError(t, err)
		assert.Equal(t, before, after, "nothing changes in the meantime")
		return nil
	}))
	err := store.WithSnapshot(t.Context(), func(queries *dbgen.Queries) error {
		return queries.DeleteCluster(t.Context(), "00000000-0000-0000-0000-000000000000")
	})
	assert.ErrorContains(t, err, "read-only")
}

func TestStore_ListUsers(t *testing.T) {
	store := newMigratedStore(t)
	for _, email := range []string{"ada@example.com", "bob_1@example.com", "eve%@example.com"} {
		require.NoError(t, execute(t, store, `INSERT INTO users (id, email, display_name, is_admin)
			VALUES (gen_random_uuid(), $1, $2, $3)`, email, "Name of "+email[:3], email[0] == 'a'))
	}
	search := func(text string, isAdmin *bool, skip, limit int32) (emails []string) {
		rows, err := store.ListUsers(t.Context(), dbgen.ListUsersParams{Text: text, IsAdmin: isAdmin, Skip: skip, MaxRows: limit})
		require.NoError(t, err)
		for _, row := range rows {
			emails = append(emails, row.User.Email)
		}
		return emails
	}
	assert.Len(t, search("", nil, 0, 10), 3)
	assert.Equal(t, []string{"bob_1@example.com"}, search("", nil, 1, 1))
	assert.Equal(t, []string{"ada@example.com"}, search("of ADA", nil, 0, 10))
	assert.Equal(t, []string{"eve%@example.com"}, search("%", nil, 0, 10), "no wildcard")
	assert.Equal(t, []string{"ada@example.com"}, search("example", new(true), 0, 10))
	count, err := store.CountUsers(t.Context(), dbgen.CountUsersParams{Text: "example", IsAdmin: new(false)})
	require.NoError(t, err)
	assert.Equal(t, int64(2), count)
}

func TestStore_ListTeams(t *testing.T) {
	store := newMigratedStore(t)
	require.NoError(t, execute(t, store, `INSERT INTO teams (id, slug, name) VALUES
		(gen_random_uuid(), 'mine', 'Mine'), (gen_random_uuid(), 'other', 'Other')`))
	viewer := read[string](t, store, `INSERT INTO users (id, email, display_name)
		VALUES (gen_random_uuid(), 'ada@example.com', '') RETURNING id::text`)
	require.NoError(t, execute(t, store, `INSERT INTO team_members (team_id, user_id, role)
		SELECT id, $1, 'owner' FROM teams WHERE slug = 'mine'`, viewer))

	list := func(everything bool) (result []string) {
		rows, err := store.ListTeams(t.Context(), dbgen.ListTeamsParams{ViewerID: viewer, Everything: everything})
		require.NoError(t, err)
		for _, row := range rows {
			role := "none"
			if row.ViewerRole != nil {
				role = *row.ViewerRole
			}
			result = append(result, row.Team.Slug+" "+role)
		}
		return result
	}
	assert.Equal(t, []string{"mine owner"}, list(false))
	assert.Equal(t, []string{"mine owner", "other none"}, list(true))
}

func TestInTx(t *testing.T) {
	store := newStore(t)
	require.NoError(t, execute(t, store, "CREATE TABLE audit_log (at timestamptz)"))
	require.NoError(t, execute(t, store, "INSERT INTO audit_log VALUES ('2020-01-01')"))
	deleteAll := func(failure error) (int64, error) {
		return InTx(t.Context(), store, func(tx *Tx) (int64, error) {
			deleted, err := tx.DeleteAuditEntries(t.Context(), time.Now())
			require.NoError(t, err)
			return deleted, failure
		})
	}
	refused := errors.New("refused")
	_, err := deleteAll(refused)
	assert.ErrorIs(t, err, refused)
	deleted, err := deleteAll(nil)
	assert.NoError(t, err)
	assert.EqualValues(t, 1, deleted, "the first attempt was rolled back")
	assert.Zero(t, read[int](t, store, "SELECT count(*) FROM audit_log"))
}

func TestOptions_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Options{URL: secret.New("hunter2")}, "hunter2")
}

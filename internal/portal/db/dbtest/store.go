package dbtest

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/postgrestest"
)

// maxConns is small, so that tests notice connections that are not returned.
const maxConns = 5

var template struct {
	once sync.Once
	url  string // of a database with all migrations applied; empty if that failed
}

// NewStore returns a Store on a database of its own, with every migration applied.
func NewStore(t *testing.T) *db.Store {
	t.Helper()
	return OpenStore(t, NewDatabase(t))
}

// NewDatabase creates a database with every migration applied and returns its URL,
// for tests that connect to it more than once.
func NewDatabase(t *testing.T) (url string) {
	t.Helper()
	// Copying a database is much faster than migrating one.
	template.once.Do(func() {
		url := postgrestest.NewDatabase(t)
		store := OpenStore(t, url)
		require.NoError(t, db.NewMigrator(store, zaptest.NewLogger(t)).Apply(t.Context()))
		store.Close() // PostgreSQL refuses to copy a database that is in use.
		template.url = url
	})
	require.NotEmpty(t, template.url, "the database could not be prepared; see the first test that failed")
	return postgrestest.CopyDatabase(t, template.url)
}

// OpenStore connects to the database at url until the test ends.
func OpenStore(t *testing.T, url string) *db.Store {
	t.Helper()
	store, err := db.Open(t.Context(), db.Options{URL: secret.New(url), MaxConns: maxConns, ApplicationName: t.Name()})
	require.NoError(t, err)
	t.Cleanup(func() {
		if t.Failed() {
			return // The test may have kept a connection, for which Close would wait forever.
		}
		store.Close()
	})
	return store
}

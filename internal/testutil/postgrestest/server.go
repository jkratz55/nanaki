package postgrestest

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// The version of the reference deployment (SPEC §5.5).
	image        = "public.ecr.aws/docker/library/postgres:18.7-alpine"
	startTimeout = time.Minute
	password     = "test"
)

// server is shared by all tests of a package. testcontainers removes the container
// shortly after the test process has ended.
var server struct {
	once      sync.Once
	address   string // empty if the server did not start
	databases atomic.Int64
}

// NewDatabase creates an empty database and returns its URL.
func NewDatabase(t *testing.T) (databaseURL string) {
	t.Helper()
	return create(t, "")
}

// CopyDatabase creates a copy of the database at the URL, to which nobody may be
// connected, and returns the URL of the copy.
func CopyDatabase(t *testing.T, original string) (databaseURL string) {
	t.Helper()
	parsed, err := url.Parse(original)
	require.NoError(t, err)
	return create(t, " TEMPLATE "+parsed.Path[1:])
}

func create(t *testing.T, option string) (databaseURL string) {
	t.Helper()
	server.once.Do(func() { server.address = start(t) })
	require.NotEmpty(t, server.address, "PostgreSQL did not start; see the first test that failed")

	conn, err := pgx.Connect(t.Context(), address("postgres"))
	require.NoError(t, err)
	defer func() { _ = conn.Close(context.WithoutCancel(t.Context())) }()
	name := fmt.Sprintf("test_%d", server.databases.Add(1))
	_, err = conn.Exec(t.Context(), "CREATE DATABASE "+name+option)
	require.NoError(t, err)
	return address(name)
}

func address(database string) string {
	return fmt.Sprintf("postgres://postgres:%s@%s/%s?sslmode=disable", password, server.address, database)
}

func start(t *testing.T) string {
	t.Helper()
	ctx := context.WithoutCancel(t.Context()) // The server outlives this test.
	container, err := testcontainers.Run(ctx, image,
		testcontainers.WithEnv(map[string]string{"POSTGRES_PASSWORD": password}),
		// Nothing has to survive a crash.
		testcontainers.WithCmd("postgres", "-c", "fsync=off", "-c", "full_page_writes=off"),
		testcontainers.WithExposedPorts("5432/tcp"),
		// The image starts the server once to set it up, and then again.
		testcontainers.WithWaitStrategyAndDeadline(startTimeout,
			wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
			wait.ForListeningPort("5432/tcp")),
	)
	require.NoError(t, err)
	endpoint, err := container.PortEndpoint(ctx, "5432/tcp", "")
	require.NoError(t, err)
	return endpoint
}

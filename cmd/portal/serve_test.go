package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/portal/auth/authtest"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/gittest"
	"github.com/jkratz55/nanaki/internal/testutil/postgrestest"
)

func newSettings(t *testing.T) config.Config {
	t.Helper()
	settings := config.Default()
	settings.DB.URL = secret.New(postgrestest.NewDatabase(t))
	settings.Ops.Address, settings.HTTP.Address, settings.GRPC.Address = freeAddress(t), freeAddress(t), "127.0.0.1:0"
	settings.HTTP.PublicURL = "http://" + settings.HTTP.Address
	settings.Auth.OIDC.IssuerURL = authtest.NewProvider(t).IssuerURL()
	settings.Auth.OIDC.ClientSecret = secret.New(authtest.ClientSecret)
	settings.GitOps.Provider, settings.GitOps.WorkDir = config.GitProviderLocal, t.TempDir()
	settings.GitOps.Local.Repository = gittest.NewRepository(t, map[string]string{"README.md": "The fleet"}).Path
	return settings
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

// get returns the status, or 0 if nobody answers.
func get(t *testing.T, url string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body)
}

func TestServe_BecomesReadyAndStops(t *testing.T) {
	settings := newSettings(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, settings, zap.NewAtomicLevel(), zaptest.NewLogger(t)) }()

	base := "http://" + settings.Ops.Address
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		status, body := get(t, base+"/readyz")
		assert.Equal(c, http.StatusOK, status, body)
	}, 30*time.Second, 50*time.Millisecond)
	status, _ := get(t, base+"/healthz")
	assert.Equal(t, http.StatusOK, status)
	status, _ = get(t, settings.HTTP.PublicURL+"/api/v1/auth/config")
	assert.Equal(t, http.StatusOK, status)
	status, body := get(t, settings.HTTP.PublicURL+"/dev/pull-requests")
	assert.Equal(t, http.StatusOK, status, body)
	assert.EventuallyWithT(t, func(c *assert.CollectT) {
		_, body := get(t, base+"/metrics")
		assert.Contains(c, body, `nanaki_portal_job_runs_total{name="retention",result="succeeded"} 1`)
		assert.Contains(c, body, `nanaki_portal_job_runs_total{name="session-cleanup",result="succeeded"} 1`)
		assert.Contains(c, body, `nanaki_portal_git_requests_total{operation="fetch",result="succeeded"} `)
		assert.Contains(c, body, `nanaki_portal_job_runs_total{name="git-indexer",result="succeeded"} `)
	}, 10*time.Second, 50*time.Millisecond)

	stop()
	select {
	case err := <-stopped:
		assert.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	status, _ = get(t, base+"/healthz")
	assert.Zero(t, status)
}

func TestServe_WithoutAutoMigrateNeedsAnUpToDateSchema(t *testing.T) {
	settings := newSettings(t)
	settings.DB.AutoMigrate = false

	err := serve(t.Context(), settings, zap.NewAtomicLevel(), zaptest.NewLogger(t))
	require.ErrorContains(t, err, `run "portal migrate"`)

	require.NoError(t, migrate(t.Context(), settings.DB, zaptest.NewLogger(t)))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	assert.NoError(t, serve(ctx, settings, zap.NewAtomicLevel(), zaptest.NewLogger(t)))
}

func TestServe_ReportsThatTheDatabaseIsUnreachable(t *testing.T) {
	settings := config.Default()
	settings.DB.URL = secret.New("postgres://nanaki:s3cr3t@127.0.0.1:1/nanaki")
	settings.Ops.Address = "127.0.0.1:0"

	err := serve(t.Context(), settings, zap.NewAtomicLevel(), zaptest.NewLogger(t))

	require.ErrorContains(t, err, "connect to the database")
	assert.NotContains(t, err.Error(), "s3cr3t")
}

func TestWebFiles(t *testing.T) {
	files, err := webFiles()
	require.NoError(t, err)
	assert.Nil(t, files, "tests are built without the web application")
}

package ops

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"
)

func TestServer_Run(t *testing.T) {
	health, level, registry := NewHealth(), zap.NewAtomicLevel(), prometheus.NewRegistry()
	promauto.With(registry).NewCounter(prometheus.CounterOpts{Name: "example_total", Help: "An example."}).Inc()
	server, err := NewServer(t.Context(), "127.0.0.1:0", health, registry, level, zaptest.NewLogger(t))
	require.NoError(t, err)
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- server.Run(ctx) }()

	call := func(method, path, body string) (int, string) {
		request, err := http.NewRequestWithContext(t.Context(), method, "http://"+server.Address()+path, strings.NewReader(body))
		require.NoError(t, err)
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		defer func() { _ = response.Body.Close() }()
		content, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, string(content)
	}
	status, _ := call(http.MethodGet, "/healthz", "")
	assert.Equal(t, http.StatusOK, status, "alive before it is ready")
	status, body := call(http.MethodGet, "/readyz", "")
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.Equal(t, "starting\n", body)
	health.Started()
	status, _ = call(http.MethodGet, "/readyz", "")
	assert.Equal(t, http.StatusOK, status)

	_, body = call(http.MethodGet, "/metrics", "")
	assert.Contains(t, body, "example_total 1")

	status, _ = call(http.MethodPut, "/loglevel", `{"level":"debug"}`)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, zap.DebugLevel, level.Level())

	stop()
	assert.NoError(t, <-stopped)
}

func TestNewServer_ReportsPortThatIsTaken(t *testing.T) {
	first, err := NewServer(t.Context(), "127.0.0.1:0", NewHealth(), prometheus.NewRegistry(), zap.NewAtomicLevel(), zap.NewNop())
	require.NoError(t, err)
	defer func() { _ = first.listener.Close() }()

	_, err = NewServer(t.Context(), first.Address(), NewHealth(), prometheus.NewRegistry(), zap.NewAtomicLevel(), zap.NewNop())

	assert.ErrorContains(t, err, "ops listener")
}

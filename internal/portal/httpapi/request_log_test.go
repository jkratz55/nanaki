package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestRequestMetrics_ObserveRequests(t *testing.T) {
	r := start(t)
	id := r.userID(t, "ada@example.com")
	r.logs.TakeAll()
	r.refused(t, "ada@example.com", http.MethodGet, "/admin/users?q=secret", nil, http.StatusForbidden)

	entries := r.logs.FilterMessage("request").All()
	require.Len(t, entries, 1, "one line for each request")
	assert.Equal(t, zapcore.InfoLevel, entries[0].Level)
	fields := entries[0].ContextMap()
	assert.Equal(t, "GET", fields["method"])
	assert.Equal(t, "/api/v1/admin/users", fields["path"])
	assert.Equal(t, "/api/v1/admin/users", fields["route"])
	assert.EqualValues(t, http.StatusForbidden, fields["status"])
	assert.NotZero(t, fields["size"])
	assert.Equal(t, "127.0.0.1", fields["remote_ip"])
	assert.Contains(t, fields, "request_id")
	assert.Contains(t, fields, "duration_seconds")
	assert.Equal(t, id, fields["user_id"])
	for _, entry := range r.logs.All() {
		for name, value := range entry.ContextMap() {
			text, _ := value.(string)
			assert.False(t, strings.Contains(text, "secret") || strings.Contains(text, "Bearer"), name)
		}
	}
}

// Streams last for hours, which would make the Portal look slow.
func TestRequestMetrics_DoNotTimeEventStreams(t *testing.T) {
	r := start(t)
	r.follow(t, http.DefaultClient, r.url+"/api/v1/events", ada)
	r.userID(t, ada)
	r.stop() // Ends the stream.
	routes := map[string][]string{}
	families, err := r.metrics.Gather()
	require.NoError(t, err)
	for _, family := range families {
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "route" {
					routes[label.GetValue()] = append(routes[label.GetValue()], family.GetName())
				}
			}
		}
	}
	assert.Equal(t, []string{"nanaki_portal_http_requests_total"}, routes[eventsRoute])
	assert.Len(t, routes["/api/v1/me"], 2)
}

func TestRequestMetrics_LabelsAreLimited(t *testing.T) {
	r := start(t)
	r.call(t, administrator, http.MethodGet, "/me", nil, nil)
	r.refused(t, administrator, http.MethodGet, "/teams/00000000-0000-0000-0000-000000000000", nil, http.StatusNotFound)
	r.get(t, http.DefaultClient, "/some/page", nil, nil)
	r.get(t, http.DefaultClient, "/api/v1/made-up", nil, nil)
	request, err := http.NewRequestWithContext(t.Context(), "MADEUP", r.url+"/api/v1/made-up", nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	_ = response.Body.Close()
	assert.NoError(t, testutil.GatherAndCompare(r.metrics, strings.NewReader(`
# HELP nanaki_portal_http_requests_total HTTP requests answered.
# TYPE nanaki_portal_http_requests_total counter
nanaki_portal_http_requests_total{method="GET",route="/api/v1/me",status="200"} 1
nanaki_portal_http_requests_total{method="GET",route="/api/v1/teams/:id",status="404"} 1
nanaki_portal_http_requests_total{method="GET",route="none",status="404"} 1
nanaki_portal_http_requests_total{method="GET",route="web",status="200"} 1
nanaki_portal_http_requests_total{method="other",route="none",status="404"} 1
`), "nanaki_portal_http_requests_total"))
	count, err := testutil.GatherAndCount(r.metrics, "nanaki_portal_http_request_duration_seconds")
	assert.NoError(t, err)
	assert.Equal(t, 5, count)
}

func TestRequestMetrics_CountsPanics(t *testing.T) {
	registry := prometheus.NewPedanticRegistry()
	router := echo.New()
	router.HTTPErrorHandler = newErrorHandler(zap.NewNop())
	router.Use(newRequestMetrics(registry).observeRequests(zap.NewNop()), middleware.Recover())
	router.GET("/api/broken", func(*echo.Context) error { panic("broken") })
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/broken", nil))
	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP nanaki_portal_http_requests_total HTTP requests answered.
# TYPE nanaki_portal_http_requests_total counter
nanaki_portal_http_requests_total{method="GET",route="/api/broken",status="500"} 1
`), "nanaki_portal_http_requests_total"))
}

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

func TestRateLimit(t *testing.T) {
	router := echo.New()
	router.HTTPErrorHandler = newErrorHandler(zap.NewNop())
	router.GET("/", func(c *echo.Context) error { return c.NoContent(http.StatusNoContent) },
		rateLimit{perSecond: 0.1, burst: 2}.middleware(byAddress))
	get := func(address string) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		request.RemoteAddr = address
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}
	assert.Equal(t, http.StatusNoContent, get("192.0.2.1:1").Code)
	assert.Equal(t, http.StatusNoContent, get("192.0.2.1:2").Code)
	refused := get("192.0.2.1:3")
	assert.Equal(t, http.StatusTooManyRequests, refused.Code)
	assert.Equal(t, "10", refused.Header().Get("Retry-After"))
	assert.Contains(t, refused.Body.String(), `"rate_limited"`)
	assert.Equal(t, http.StatusNoContent, get("192.0.2.2:1").Code, "another client")
}

func TestRateLimit_ProtectsLogin(t *testing.T) {
	r := start(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for range loginLimit.burst {
		assert.Equal(t, http.StatusFound, r.get(t, client, "/auth/login", nil, nil).status)
	}
	assert.Equal(t, http.StatusTooManyRequests, r.get(t, client, "/auth/login", nil, nil).status)
	assert.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/me", nil, nil).status, "not the API")
}

func TestRateLimit_CountsCallersOfTheAPISeparately(t *testing.T) {
	r := start(t)
	header := http.Header{"Authorization": {"Bearer " + r.token("ada@example.com")}}
	limited := false
	for range 20 * apiLimit.burst {
		if r.get(t, http.DefaultClient, "/api/v1/capabilities", header, nil).status == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	assert.True(t, limited)
	assert.Equal(t, http.StatusOK, r.call(t, "grace@example.com", http.MethodGet, "/me", nil, nil).status)
}

func TestRateLimit_LimitsRevealingPerUser(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	reveal := "/instances/" + r.instance(t, "a").ID.String() + "/credentials/reveal"
	attempt := func(user string) int { return r.call(t, user, http.MethodPost, reveal, nil, nil).status }
	for range revealLimit.burst {
		assert.Equal(t, http.StatusConflict, attempt("ada@example.com"), "the cluster is offline")
	}
	assert.Equal(t, http.StatusTooManyRequests, attempt("ada@example.com"))
	assert.NotEqual(t, http.StatusTooManyRequests, attempt("grace@example.com"))
	assert.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/me", nil, nil).status, "only that")
}

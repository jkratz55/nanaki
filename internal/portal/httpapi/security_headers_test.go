package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
)

func TestSetSecurityHeaders(t *testing.T) {
	for _, httpsOnly := range []bool{true, false} {
		router := echo.New()
		router.Use(setSecurityHeaders(httpsOnly))
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
		header := recorder.Header()
		assert.Contains(t, header.Get("Content-Security-Policy"), "default-src 'self';")
		assert.Contains(t, header.Get("Content-Security-Policy"), "frame-ancestors 'none'")
		assert.Equal(t, "nosniff", header.Get("X-Content-Type-Options"))
		assert.Equal(t, "same-origin", header.Get("Referrer-Policy"))
		assert.Equal(t, httpsOnly, header.Get("Strict-Transport-Security") != "")
	}
}

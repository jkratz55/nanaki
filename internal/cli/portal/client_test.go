package portal

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestWithLogging_LogsNeitherHeadersNorContents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Request-Id", "request-1")
		_, _ = w.Write([]byte("s3cret"))
	}))
	defer server.Close()
	core, logs := observer.New(zap.DebugLevel)
	client := WithLogging(server.Client(), zap.New(core))
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api?name=orders", http.NoBody)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer s3cret")
	response, err := client.Do(request)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())

	entry := logs.All()[0]
	fields := entry.ContextMap()
	assert.Equal(t, server.URL+"/api?name=orders", fields["url"])
	assert.Equal(t, int64(200), fields["status"])
	assert.Equal(t, "request-1", fields["request_id"])
	assert.NotContains(t, fields, "Authorization")
	assert.NotContains(t, fmt.Sprint(fields), "s3cret")
	assert.Empty(t, server.Client().Transport.(*http.Transport).ProxyConnectHeader, "the original client stays as it is")
}

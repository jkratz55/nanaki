package tracing

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewProvider_SendsSpansToTheCollector(t *testing.T) {
	received := make(chan string, 10)
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- r.URL.Path + " " + string(body)
	}))
	defer collector.Close()
	t.Setenv(endpointVariable, collector.URL)
	provider, err := NewProvider(t.Context(), "1.2.3")
	require.NoError(t, err)
	_, span := provider.Tracer().Start(t.Context(), "something")
	span.End()
	require.NoError(t, provider.Close(t.Context()))
	sent := <-received
	for _, want := range []string{"/v1/traces ", "something", "nanaki-portal", "1.2.3"} {
		assert.Contains(t, sent, want)
	}
}

func TestNewProvider_DoesNothingWithoutACollector(t *testing.T) {
	t.Setenv(endpointVariable, "")
	provider, err := NewProvider(t.Context(), "1.2.3")
	require.NoError(t, err)
	_, span := provider.Tracer().Start(t.Context(), "something")
	assert.False(t, span.IsRecording())
	assert.NoError(t, provider.Close(t.Context()))
}

func TestNewProvider_RefusesOtherProtocols(t *testing.T) {
	t.Setenv(endpointVariable, "http://localhost:4317")
	t.Setenv(protocolVariable, "grpc")
	_, err := NewProvider(t.Context(), "1.2.3")
	assert.ErrorContains(t, err, "only http/protobuf")
}

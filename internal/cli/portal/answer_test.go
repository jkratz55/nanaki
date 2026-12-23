package portal

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
)

func TestRead_RecognizesStrangers(t *testing.T) {
	tests := []struct {
		status            int
		contentType, body string
		message           string
		isTransient       bool
	}{
		{200, "text/html", "<!doctype html>", "with something other than JSON", false},
		{502, "text/html", "<h1>Bad gateway</h1>", "502 Bad Gateway", true},
		{404, "text/plain", "404 page not found", "404 Not Found", false},
		{302, "text/html", "", "302 Found", false},
	}
	for _, test := range tests {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", test.contentType)
			w.WriteHeader(test.status)
			_, _ = w.Write([]byte(test.body))
		}))
		client, err := New(server.URL, nil, server.Client())
		require.NoError(t, err)
		_, err = Read[apiclient.AuthConfig](client.GetAuthConfig(t.Context())) //nolint:bodyclose // Read closes it.
		assert.ErrorContains(t, err, test.message)
		assert.ErrorContains(t, err, "is this the address of the Portal?")
		assert.Equal(t, test.isTransient, IsTransient(err), test.status)
		server.Close()
	}
}

package outbound

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewClient_TrustsTheExtraAuthority(t *testing.T) {
	server := httptest.NewTLSServer(http.RedirectHandler("https://elsewhere.example.com", http.StatusTemporaryRedirect))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "ca.pem")
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	require.NoError(t, os.WriteFile(file, certificate, 0o600))

	get := func(extraCAFile string) (int, error) {
		client, err := NewClient(extraCAFile, time.Second)
		require.NoError(t, err)
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
		require.NoError(t, err)
		response, err := client.Do(request)
		if err != nil {
			return 0, err
		}
		defer func() { _ = response.Body.Close() }()
		return response.StatusCode, nil
	}

	_, err := get("")
	require.Error(t, err)
	status, err := get(file)
	require.NoError(t, err)
	assert.Equal(t, http.StatusTemporaryRedirect, status, "redirects are not followed")
}

func TestNewClient_RefusesUnusableBundle(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ca.pem")
	_, err := NewClient(file, 0)
	require.ErrorContains(t, err, "read the extra certificate authorities")

	require.NoError(t, os.WriteFile(file, []byte("nothing"), 0o600))
	_, err = NewClient(file, 0)
	require.ErrorContains(t, err, "contains no certificate")
}

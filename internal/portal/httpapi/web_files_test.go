package httpapi

import (
	"io"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// webApplication looks like what Vite builds.
var webApplication = fstest.MapFS{
	"index.html":           {Data: []byte("<html>index</html>")},
	"init-color-scheme.js": {Data: []byte("scheme()")},
	"assets/app-1f3a.js":   {Data: []byte("app()")},
}

func TestServeWeb(t *testing.T) {
	r := start(t)
	for _, test := range []struct {
		path, content, caching string
		status                 int
	}{
		{"/", "<html>index</html>", "no-cache", http.StatusOK},
		{"/instances/1234", "<html>index</html>", "no-cache", http.StatusOK},
		{"/apiary", "<html>index</html>", "no-cache", http.StatusOK},
		{"/assets/", "<html>index</html>", "no-cache", http.StatusOK},
		{"/init-color-scheme.js", "scheme()", "no-cache", http.StatusOK},
		{"/assets/app-1f3a.js", "app()", "public, max-age=31536000, immutable", http.StatusOK},
		{"/assets/app-0000.js", "", "", http.StatusNotFound}, // of an older version
		{"/api/v1/nothing", "", "no-store", http.StatusNotFound},
		{"/api", "", "no-store", http.StatusNotFound},
		{"/auth/nothing", "", "no-store", http.StatusNotFound},
		{"/webhooks/nothing", "", "no-store", http.StatusNotFound},
		{"/dev/pull-requests", "", "no-store", http.StatusNotFound},
	} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.url+test.path, nil)
		require.NoError(t, err)
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		content, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		require.NoError(t, err)
		assert.Equal(t, test.status, response.StatusCode, test.path)
		assert.Equal(t, test.caching, response.Header.Get("Cache-Control"), test.path)
		if test.status == http.StatusOK {
			assert.Equal(t, test.content, string(content), test.path)
		} else {
			assert.Contains(t, string(content), `"code":"not_found"`, test.path)
		}
	}
}

func TestServeWeb_OnlyReads(t *testing.T) {
	r := start(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, r.url+"/instances", nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	_ = response.Body.Close()
	assert.Equal(t, http.StatusNotFound, response.StatusCode)
}

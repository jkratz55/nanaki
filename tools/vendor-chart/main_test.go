package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serveChart serves a repository with one version of the chart "redis-ha".
func serveChart(t *testing.T) (repository, pin) {
	t.Helper()
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	writer := tar.NewWriter(compressed)
	content := []byte("name: redis-ha\nversion: 1.2.3\nappVersion: 8.12.2\n")
	require.NoError(t, writer.WriteHeader(&tar.Header{Name: "redis-ha/Chart.yaml", Typeflag: tar.TypeReg, Size: int64(len(content))}))
	_, err := writer.Write(content)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	require.NoError(t, compressed.Close())

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	mux.HandleFunc("/index.yaml", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "entries:\n  redis-ha:\n  - version: 1.2.3\n    urls: [%s/redis-ha.tgz]\n", server.URL)
	})
	mux.HandleFunc("/redis-ha.tgz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive.Bytes())
	})
	digest := sha256.Sum256(archive.Bytes())
	return repository{url: server.URL, client: server.Client()}, pin{"redis-ha", "1.2.3", hex.EncodeToString(digest[:])}
}

func TestRun_ReplacesTheChart(t *testing.T) {
	repo, chart := serveChart(t)
	out := t.TempDir()
	old := filepath.Join(out, "redis-ha")
	require.NoError(t, os.Mkdir(old, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(old, "Chart.yaml"), []byte("name: redis-ha"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(old, "removed-upstream.yaml"), nil, 0o600))

	require.NoError(t, run(t.Context(), repo, chart, out))

	assert.NoFileExists(t, filepath.Join(old, "removed-upstream.yaml"))
	written, err := os.ReadFile(filepath.Join(out, "CHART.lock"))
	require.NoError(t, err)
	assert.Equal(t, "appVersion: 8.12.2\nsha256: "+chart.sha256+"\nversion: 1.2.3\n", string(written))
	entries, err := os.ReadDir(out)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "the staging directory must be gone")
}

func TestRun_ChangesNothingOnFailure(t *testing.T) {
	repo, chart := serveChart(t)
	for name, tt := range map[string]struct {
		change func(*pin)
		want   string
	}{
		"other digest":    {func(p *pin) { p.sha256 = "00" }, "has SHA-256"},
		"missing version": {func(p *pin) { p.version = "9.9.9" }, "has no chart"},
	} {
		t.Run(name, func(t *testing.T) {
			out, wanted := t.TempDir(), chart
			tt.change(&wanted)
			assert.ErrorContains(t, run(t.Context(), repo, wanted, out), tt.want)
			assert.NoFileExists(t, filepath.Join(out, "CHART.lock"))
		})
	}
}

func TestReplaceChart_KeepsForeignDirectories(t *testing.T) {
	target := t.TempDir()
	keep := filepath.Join(target, "important.txt")
	require.NoError(t, os.WriteFile(keep, nil, 0o600))
	assert.Error(t, replaceChart(t.TempDir(), target, "redis-ha"))
	assert.FileExists(t, keep)
}

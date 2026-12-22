package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pack(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	writer := tar.NewWriter(compressed)
	for _, header := range headers {
		content := []byte("content of " + header.Name)
		if header.Typeflag == tar.TypeReg {
			header.Size = int64(len(content))
		}
		require.NoError(t, writer.WriteHeader(&header))
		if header.Typeflag == tar.TypeReg {
			_, err := writer.Write(content)
			require.NoError(t, err)
		}
	}
	require.NoError(t, writer.Close())
	require.NoError(t, compressed.Close())
	return archive.Bytes()
}

func TestExtract_WritesNestedFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, extract(pack(t, tar.Header{Name: "chart/templates/_helpers.tpl", Typeflag: tar.TypeReg}), dir))
	content, err := os.ReadFile(filepath.Join(dir, "chart/templates/_helpers.tpl"))
	require.NoError(t, err)
	assert.Equal(t, "content of chart/templates/_helpers.tpl", string(content))
}

func TestExtract_RefusesUnsafeEntries(t *testing.T) {
	for name, header := range map[string]tar.Header{
		"parent path":   {Name: "../escaped", Typeflag: tar.TypeReg},
		"absolute path": {Name: "/escaped", Typeflag: tar.TypeReg},
		"link":          {Name: "link", Linkname: "/etc", Typeflag: tar.TypeSymlink},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "out")
			require.NoError(t, os.Mkdir(dir, 0o750))
			assert.Error(t, extract(pack(t, header), dir))
			assert.NoFileExists(t, filepath.Join(filepath.Dir(dir), "escaped"))
		})
	}
}

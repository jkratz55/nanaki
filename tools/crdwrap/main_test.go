package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun_RemovesOnlyItsOwnStaleFiles(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	write := func(directory, name, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(directory, name), []byte(content), 0o600))
	}
	write(in, "things.yaml", crd)
	write(out, "removed.yaml", header+"kind: CustomResourceDefinition\n"+footer)
	write(out, "handwritten.yaml", "kind: ConfigMap\n")

	require.NoError(t, run(in, out))

	assert.FileExists(t, filepath.Join(out, "things.yaml"))
	assert.NoFileExists(t, filepath.Join(out, "removed.yaml"))
	assert.FileExists(t, filepath.Join(out, "handwritten.yaml"), "files crdwrap did not write are left alone")
}

func TestRun_FailsWithoutCRDs(t *testing.T) {
	require.ErrorContains(t, run(t.TempDir(), t.TempDir()), "no CRDs")
}

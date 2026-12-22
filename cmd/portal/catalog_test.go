package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/testutil/postgrestest"
)

// runCatalog runs "portal catalog" on a database and returns its standard output.
func runCatalog(t *testing.T, url, input string, arguments ...string) (string, error) {
	t.Helper()
	t.Setenv("NANAKI_DB__URL", url)
	command := newCatalogCommand(new(string))
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&output)
	command.SetIn(strings.NewReader(input))
	command.SetArgs(arguments)
	command.SilenceUsage = true
	err := command.ExecuteContext(t.Context())
	return output.String(), err
}

func TestNewCatalogCommand(t *testing.T) {
	url := dbtest.NewDatabase(t)
	path := filepath.Join(t.TempDir(), "catalog.yaml")
	_, err := runCatalog(t, url, "formatVersion: 1\nteams: [{slug: payments, name: Payments}]", "import", "--file", "-")
	require.NoError(t, err)

	_, err = runCatalog(t, url, "", "export", "--file", path)
	require.NoError(t, err)
	written, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(written), "slug: payments")
	files, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, files, 1, "no temporary file stays")
	printed, err := runCatalog(t, url, "", "export")
	require.NoError(t, err)
	assert.Equal(t, string(written), printed)

	_, err = runCatalog(t, url, "", "import", "--file", path)
	require.NoError(t, err)
	_, err = runCatalog(t, url, "", "import")
	require.ErrorContains(t, err, `"file" not set`)
	_, err = runCatalog(t, url, "formatVersion: 1\nteams: [{slug: a}]", "import", "--file", "-")
	require.ErrorContains(t, err, "teams[0].name: must not be empty")
}

func TestNewCatalogCommand_NeedsTheCurrentSchema(t *testing.T) {
	_, err := runCatalog(t, postgrestest.NewDatabase(t), "", "export")
	require.ErrorContains(t, err, "portal migrate")
}

package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/testutil/gittest"
)

func TestNewReindexCommand(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"clusters/kind/redis/a.yaml": "nonsense"})
	directory, url := t.TempDir(), dbtest.NewDatabase(t)
	for name, value := range map[string]string{
		"NANAKI_DB__URL": url, "NANAKI_DEVMODE": "true", "NANAKI_HTTP__PUBLICURL": "http://localhost:8080",
		"NANAKI_GITOPS__PROVIDER": "local", "NANAKI_GITOPS__LOCAL__REPOSITORY": remote.Path, "NANAKI_GITOPS__WORKDIR": directory,
		"NANAKI_GITOPS__AUTHOR__EMAIL": "nanaki@example.com", "NANAKI_AUTH__OIDC__ISSUERURL": "http://localhost:1",
		"NANAKI_AUTH__OIDC__CLIENTSECRET": "unused",
	} {
		t.Setenv(name, value)
	}
	run := func() (string, error) {
		command := newReindexCommand(new(string))
		var output bytes.Buffer
		command.SetOut(&output)
		command.SilenceUsage, command.SilenceErrors = true, true
		command.SetArgs(nil)
		err := command.ExecuteContext(t.Context())
		return output.String(), err
	}
	store := dbtest.OpenStore(t, url)
	for range 2 {
		dbtest.Execute(t, store, `UPDATE indexer_warnings SET resolved_at = now()`) // It comes back.
		output, err := run()
		require.NoError(t, err)
		assert.Contains(t, output, "Commit "+remote.Head("main")+": 0 instances, 1 warnings\nclusters/kind/redis/a.yaml: The file cannot be read")
	}
	files, err := os.ReadDir(directory)
	require.NoError(t, err)
	assert.Empty(t, files, "the clone is temporary")

	t.Setenv("NANAKI_GITOPS__LOCAL__REPOSITORY", directory)
	_, err = run()
	require.Error(t, err)
	t.Setenv("NANAKI_GITOPS__AUTHOR__EMAIL", "")
	_, err = run()
	require.ErrorContains(t, err, "invalid configuration")
}

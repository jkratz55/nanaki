package gittest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Repository is a bare repository in a temporary directory, with the branch main.
type Repository struct {
	Path string
	t    *testing.T
}

// NewRepository returns a repository with one commit that contains files.
func NewRepository(t *testing.T, files map[string]string) *Repository {
	t.Helper()
	r := &Repository{Path: filepath.Join(t.TempDir(), "fleet.git"), t: t}
	require.NoError(t, os.Mkdir(r.Path, 0o750))
	r.Git("init", "--quiet", "--bare", "--initial-branch=main")
	r.Commit("main", files)
	return r
}

// Git runs git in the repository and returns what it prints.
func (r *Repository) Git(arguments ...string) string {
	r.t.Helper()
	output, err := r.git("", nil, arguments...)
	require.NoError(r.t, err, "git %s: %s", strings.Join(arguments, " "), output)
	return output
}

// Commit adds a commit to a branch, which it creates if necessary, and returns the
// commit. An empty content deletes a file.
func (r *Repository) Commit(branch string, files map[string]string) string {
	r.t.Helper()
	index := []string{"GIT_INDEX_FILE=" + filepath.Join(r.t.TempDir(), "index")}
	run := func(input string, arguments ...string) string {
		output, err := r.git(input, index, arguments...)
		require.NoError(r.t, err, "git %s: %s", strings.Join(arguments, " "), output)
		return output
	}
	arguments := []string{"commit-tree", "-m", "test"}
	if parent, err := r.git("", nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		arguments = append(arguments, "-p", parent)
		run("", "read-tree", parent)
	}
	for path, content := range files {
		if content == "" {
			run("", "rm", "--quiet", "--cached", path)
			continue
		}
		run("", "update-index", "--add", "--cacheinfo", "100644,"+run(content, "hash-object", "-w", "--stdin")+","+path)
	}
	commit := run("", append(arguments, run("", "write-tree"))...)
	run("", "update-ref", "refs/heads/"+branch, commit)
	return commit
}

// Head returns the head commit of a branch, or an empty text if it does not exist.
func (r *Repository) Head(branch string) string {
	r.t.Helper()
	commit, _ := r.git("", nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch) // Fails if it does not exist.
	return commit
}

func (r *Repository) git(input string, environment []string, arguments ...string) (string, error) {
	command := exec.CommandContext(r.t.Context(), "git", arguments...) //nolint:gosec // The arguments come from tests.
	command.Dir = r.Path
	command.Stdin = strings.NewReader(input)
	// Neither the configuration nor the name of whoever runs the tests may matter.
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Someone", "GIT_AUTHOR_EMAIL=someone@example.com",
		"GIT_COMMITTER_NAME=Someone", "GIT_COMMITTER_EMAIL=someone@example.com")
	command.Env = append(command.Env, environment...)
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	err := command.Run()
	return strings.TrimSpace(output.String()), err
}

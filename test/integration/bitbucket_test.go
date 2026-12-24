package integration

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/outbound"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/gitops/bitbucketdc"
	"github.com/jkratz55/nanaki/internal/portal/gitops/gitrepo"
	"github.com/jkratz55/nanaki/internal/secret"
)

// bitbucketServer is a repository in a real Bitbucket Data Center, for finding out
// whether that behaves as Nanaki expects (SPEC §13.6.4).
type bitbucketServer struct {
	url, project, repository string
	username, email          string // of the user whose token it is
	token                    secret.Value
	extraCAFile              string // optional
}

// newBitbucketServer skips the test unless the environment names a server. The test
// merges pull requests, so the repository must be one that nobody needs.
func newBitbucketServer(t *testing.T) bitbucketServer {
	t.Helper()
	const prefix = "NANAKI_TEST_BITBUCKET_"
	if os.Getenv(prefix+"URL") == "" {
		t.Skip("needs " + prefix + "URL, _PROJECT, _REPOSITORY, _USERNAME, _EMAIL and _TOKEN; see SPEC §13.6.4")
	}
	required := func(name string) string {
		value := os.Getenv(prefix + name)
		require.NotEmpty(t, value, prefix+name)
		return value
	}
	return bitbucketServer{
		url: required("URL"), project: required("PROJECT"), repository: required("REPOSITORY"),
		username: required("USERNAME"), email: required("EMAIL"), token: secret.New(required("TOKEN")),
		extraCAFile: os.Getenv(prefix + "CA_FILE"),
	}
}

func (s bitbucketServer) client(t *testing.T, token secret.Value) *bitbucketdc.Client {
	t.Helper()
	httpClient, err := outbound.NewClient(s.extraCAFile, 20*time.Second)
	require.NoError(t, err)
	return bitbucketdc.NewClient(bitbucketdc.Options{
		BaseURL: s.url, ProjectKey: s.project, RepositorySlug: s.repository, Token: token, RequestsPerSecond: 4,
	}, httpClient, noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zaptest.NewLogger(t))
}

func (s bitbucketServer) gitURL() string {
	return s.url + "/scm/" + s.project + "/" + s.repository + ".git"
}

// pushAgain adds a commit to a branch, which a gitops.Repo refuses to do.
func (s bitbucketServer) pushAgain(t *testing.T, branch string) {
	t.Helper()
	directory := t.TempDir()
	for _, arguments := range [][]string{
		{"clone", "--quiet", "--branch", branch, s.gitURL(), "."},
		{"commit", "--quiet", "--allow-empty", "--message", "an addition that nobody has approved"},
		{"push", "--quiet", "origin", "HEAD"},
	} {
		command := exec.CommandContext(t.Context(), "git", arguments...) //nolint:gosec // The arguments are from this test.
		command.Dir = directory
		// In the environment, because everybody on the machine can read arguments.
		command.Env = append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader",
			"GIT_CONFIG_VALUE_0=Authorization: Bearer "+s.token.Reveal(), "GIT_TERMINAL_PROMPT=0",
			"GIT_AUTHOR_NAME=Somebody", "GIT_AUTHOR_EMAIL="+s.email, "GIT_COMMITTER_NAME=Somebody", "GIT_COMMITTER_EMAIL="+s.email)
		if s.extraCAFile != "" {
			command.Env = append(command.Env, "GIT_SSL_CAINFO="+s.extraCAFile)
		}
		output, err := command.CombinedOutput()
		require.NoError(t, err, "git %s: %s", arguments[0], output)
	}
}

func TestBitbucketServer(t *testing.T) {
	server := newBitbucketServer(t)
	httpClient, err := outbound.NewClient(server.extraCAFile, 0)
	require.NoError(t, err)
	gitrepo.InstallTransport(httpClient)
	client := server.client(t, server.token)
	require.NoError(t, client.Check(t.Context()))
	require.ErrorContains(t, server.client(t, secret.New("wrong")).Check(t.Context()), "401")

	options := gitrepo.Options{
		URL: server.gitURL(), WorkDir: t.TempDir(), Auth: gitrepo.BasicAuth(server.username, server.token),
		Author: gitrepo.Author{Name: "Nanaki", Email: server.email},
	}
	_, err = gitrepo.New(options, clock.System{}, zaptest.NewLogger(t)).Sync(t.Context())
	require.NoError(t, err, "gitAuth: basic")
	options.WorkDir, options.Auth = t.TempDir(), gitrepo.BearerAuth(server.token)
	repo := gitrepo.New(options, clock.System{}, zaptest.NewLogger(t))

	file := "nanaki-contract-test/" + naming.NewID() + ".txt"
	// propose opens a pull request that writes the file, or deletes it.
	propose := func(t *testing.T, content []byte) (gitops.PullRequest, string) {
		t.Helper()
		base, err := repo.Sync(t.Context())
		require.NoError(t, err)
		branch := gitops.BranchPrefix + naming.NewID()
		t.Cleanup(func() { assert.NoError(t, repo.DeleteRemoteBranch(context.WithoutCancel(t.Context()), branch)) })
		commit, err := repo.PushBranch(t.Context(), gitops.PushRequest{
			Branch: branch, Base: base, Message: "nanaki: contract test", Edits: []gitops.FileEdit{{Path: file, Content: content}},
		})
		require.NoError(t, err)
		request := gitops.OpenRequest{Branch: branch, Title: "nanaki: contract test", Description: "| a | table |\n|---|---|"}
		opened, err := client.Open(t.Context(), request)
		require.NoError(t, err)
		assert.Equal(t, gitops.PullRequestOpen, opened.State)
		assert.Equal(t, commit, opened.Head)
		assert.NotEmpty(t, opened.URL)
		again, err := client.Open(t.Context(), request)
		require.NoError(t, err, "a second attempt finds the pull request of the first")
		assert.Equal(t, opened.ID, again.ID)
		return opened, branch
	}
	merge := func(t *testing.T, pull gitops.PullRequest) (head string) {
		t.Helper()
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			mergeability, err := client.Mergeability(t.Context(), pull.ID)
			assert.NoError(c, err)
			assert.True(c, mergeability.Mergeable, "%+v", mergeability)
		}, time.Minute, time.Second)
		merged, err := client.Merge(t.Context(), pull.ID, pull.Version, "Approved in Nanaki")
		require.NoError(t, err)
		assert.Equal(t, gitops.PullRequestMerged, merged.State)
		head, err = repo.Sync(t.Context())
		require.NoError(t, err)
		assert.Equal(t, head, merged.MergeCommit)
		return head
	}

	t.Run("out of date", func(t *testing.T) {
		pull, branch := propose(t, []byte("1"))
		require.NoError(t, client.Comment(t.Context(), pull.ID, "A comment"))
		server.pushAgain(t, branch)
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			current, err := client.Get(t.Context(), pull.ID)
			assert.NoError(c, err)
			assert.NotEqual(c, pull.Head, current.Head)
		}, time.Minute, time.Second)
		_, err := client.Merge(t.Context(), pull.ID, pull.Version, "")
		require.ErrorIs(t, err, gitops.ErrOutOfDate, "a push has to change the version, or approvals could be misused")
		require.NoError(t, client.Decline(t.Context(), pull.ID, pull.Version, "Declined in Nanaki"))
		declined, err := client.Get(t.Context(), pull.ID)
		require.NoError(t, err)
		assert.Equal(t, gitops.PullRequestDeclined, declined.State)
	})
	t.Run("merge", func(t *testing.T) {
		pull, _ := propose(t, []byte("2"))
		content, found, err := repo.ReadFile(t.Context(), merge(t, pull), file)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, "2", string(content))
		pull, _ = propose(t, nil)
		_, found, err = repo.ReadFile(t.Context(), merge(t, pull), file)
		require.NoError(t, err)
		assert.False(t, found, "deleted")
	})
	t.Run("unknown", func(t *testing.T) {
		_, err := client.Get(t.Context(), 1<<30)
		assert.ErrorIs(t, err, gitops.ErrUnknownPullRequest)
	})
}

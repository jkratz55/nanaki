package gitops

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestNewMeteredRepo(t *testing.T) {
	registry, host := prometheus.NewRegistry(), newFakeHost()
	repo := NewMeteredRepo(host, registry)
	_, err := repo.Sync(t.Context())
	require.NoError(t, err)
	_, err = repo.PushBranch(t.Context(), PushRequest{Branch: "b", Base: "c0"})
	require.NoError(t, err)
	_, _, err = repo.RemoteBranchHead(t.Context(), "b")
	require.NoError(t, err)
	host.broken["DeleteRemoteBranch"] = errUnavailable
	require.ErrorIs(t, repo.DeleteRemoteBranch(t.Context(), "b"), errUnavailable)
	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP nanaki_portal_git_requests_total Operations on the remote fleet repository with the Git protocol, by result (succeeded, failed).
# TYPE nanaki_portal_git_requests_total counter
nanaki_portal_git_requests_total{operation="delete_branch",result="failed"} 1
nanaki_portal_git_requests_total{operation="fetch",result="succeeded"} 1
nanaki_portal_git_requests_total{operation="list",result="succeeded"} 1
nanaki_portal_git_requests_total{operation="push",result="succeeded"} 1
`)))
}

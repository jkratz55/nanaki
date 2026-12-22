package localprovider

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/testutil/gittest"
)

func TestHandler(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"a": "1"})
	remote.Git("branch", "x")
	remote.Commit("x", map[string]string{"b": "1"})
	remote.Git("branch", "y")
	pulls := newPullRequests(t, remote)
	handler := Handler(pulls)
	send := func(method, target string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), method, target, nil))
		return response
	}
	mustOpen(t, pulls, "x")
	mustOpen(t, pulls, "y")
	admin, dev := gitops.Reviewer{Slug: "admin@example.com", Email: "admin@example.com"}, gitops.Reviewer{Slug: "dev@example.com", Email: "dev@example.com"}

	for _, step := range []struct {
		target               string
		status               int
		approvers, needsWork []gitops.Reviewer
		state                gitops.PullRequestState
	}{
		{"1/approve", http.StatusBadRequest, nil, nil, gitops.PullRequestOpen},
		{"1/approve?user=admin@example.com", http.StatusNoContent, []gitops.Reviewer{admin}, nil, gitops.PullRequestOpen},
		{"1/needs-work?user=dev@example.com", http.StatusNoContent, []gitops.Reviewer{admin}, []gitops.Reviewer{dev}, gitops.PullRequestOpen},
		{"1/approve?user=dev@example.com", http.StatusNoContent, []gitops.Reviewer{admin, dev}, nil, gitops.PullRequestOpen},
		{"1/dance", http.StatusNotFound, []gitops.Reviewer{admin, dev}, nil, gitops.PullRequestOpen},
		{"9/approve?user=dev@example.com", http.StatusNotFound, []gitops.Reviewer{admin, dev}, nil, gitops.PullRequestOpen},
		{"x/approve", http.StatusNotFound, []gitops.Reviewer{admin, dev}, nil, gitops.PullRequestOpen},
		{"1/merge", http.StatusNoContent, []gitops.Reviewer{admin, dev}, nil, gitops.PullRequestMerged},
		{"1/decline", http.StatusConflict, []gitops.Reviewer{admin, dev}, nil, gitops.PullRequestMerged},
	} {
		assert.Equal(t, step.status, send(http.MethodPost, "/dev/pull-requests/"+step.target).Code, step.target)
		pull, err := pulls.Get(t.Context(), 1)
		require.NoError(t, err)
		assert.ElementsMatch(t, step.approvers, pull.Approvers, step.target)
		assert.ElementsMatch(t, step.needsWork, pull.NeedsWork, step.target)
		assert.Equal(t, step.state, pull.State, step.target)
	}
	assert.Equal(t, "1", remote.Git("show", "main:b"))
	assert.Equal(t, http.StatusNoContent, send(http.MethodPost, "/dev/pull-requests/2/decline").Code)

	single := send(http.MethodGet, "/dev/pull-requests/2")
	assert.Equal(t, http.StatusOK, single.Code)
	assert.Contains(t, single.Body.String(), `"State":"DECLINED"`)
	assert.Equal(t, http.StatusNotFound, send(http.MethodGet, "/dev/pull-requests/9").Code)

	list := send(http.MethodGet, "/dev/pull-requests")
	assert.Equal(t, http.StatusOK, list.Code)
	assert.Contains(t, list.Body.String(), `"State":"DECLINED"`)
	assert.Contains(t, list.Body.String(), `"URL":"`+listURL+`/1"`)
	assert.Equal(t, http.StatusMethodNotAllowed, send(http.MethodGet, "/dev/pull-requests/1/merge").Code)
}

package bitbucketdc

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

func TestError_Is(t *testing.T) {
	outOfDate := newError(http.StatusConflict, fixture(t, "error-out-of-date.json"))
	unknown := newError(http.StatusNotFound, fixture(t, "error-no-such-pull-request.json"))
	assert.ErrorIs(t, outOfDate, gitops.ErrOutOfDate)
	assert.NotErrorIs(t, outOfDate, gitops.ErrUnknownPullRequest)
	assert.ErrorIs(t, unknown, gitops.ErrUnknownPullRequest)
	assert.NotErrorIs(t, unknown, gitops.ErrOutOfDate)
	// Older versions had another package.
	old := newError(http.StatusConflict, []byte(`{"errors": [{"exceptionName": "com.atlassian.stash.pull.PullRequestOutOfDateException"}]}`))
	assert.ErrorIs(t, old, gitops.ErrOutOfDate)
}

func TestError_Error(t *testing.T) {
	err := newError(http.StatusUnauthorized, fixture(t, "error-not-permitted.json"))
	assert.Equal(t, "bitbucket answered 401 Unauthorized: You are not permitted to access this resource "+
		"(gitops.bitbucket.token is wrong or has expired, or its user lacks a permission)", err.Error())
	assert.Equal(t, "bitbucket answered 502 Bad Gateway", newError(http.StatusBadGateway, []byte("<html>")).Error())
}

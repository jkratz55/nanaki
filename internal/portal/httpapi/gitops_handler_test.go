package httpapi

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestGitOpsHandler(t *testing.T) {
	r := startWith(t, func(settings *config.Config) {
		withWebhooks(settings)
		settings.GitOps.Bitbucket.ProjectKey, settings.GitOps.Bitbucket.RepositorySlug = "OPS", "fleet"
	})
	status := func() (status apigen.GitOpsStatus) {
		require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/admin/gitops/status", nil, &status).status)
		return status
	}
	fresh := status()
	assert.Equal(t, []any{"bitbucket-datacenter", "OPS/fleet", true}, []any{fresh.Provider, fresh.Repository, fresh.WebhookEnabled})
	assert.Nil(t, fresh.IndexedCommit)
	assert.NotNil(t, fresh.Warnings)

	r.execute(t, `INSERT INTO git_state (id, head, indexed_commit, indexed_at, last_error) VALUES (true, 'c2', 'c1', now(), 'no')`)
	r.execute(t, `INSERT INTO indexer_warnings (id, path, commit, message, resolved_at) VALUES
		('01891f0e-0000-7000-8000-000000000001', 'a.yaml', 'c1', 'bad', NULL),
		('01891f0e-0000-7000-8000-000000000002', 'b.yaml', 'c1', 'bad', now())`)
	known := status()
	assert.Equal(t, []string{"c2", "c1", "no"}, []string{*known.Head, *known.IndexedCommit, *known.LastError})
	require.Len(t, known.Warnings, 1)
	assert.Equal(t, []string{"a.yaml", "c1", "bad"}, []string{known.Warnings[0].Path, known.Warnings[0].Commit, known.Warnings[0].Message})

	channels := listen(t, r)
	assert.Equal(t, http.StatusAccepted, r.call(t, administrator, http.MethodPost, "/admin/gitops/reindex", nil, nil).status)
	assert.Equal(t, []string{"nanaki_fleet"}, channels())
	assert.Nil(t, status().IndexedCommit)
	assert.Equal(t, []string{"success"}, r.outcomes(t, "fleet.reindex"))

	path := "/admin/gitops/warnings/" + known.Warnings[0].ID.String() + "/resolve"
	for range 2 {
		assert.Equal(t, http.StatusNoContent, r.call(t, administrator, http.MethodPost, path, nil, nil).status)
	}
	assert.Empty(t, status().Warnings)
	r.refused(t, administrator, http.MethodPost, "/admin/gitops/warnings/"+uuid.NewString()+"/resolve", nil, http.StatusNotFound)
	r.refused(t, "ada@example.com", http.MethodPost, "/admin/gitops/reindex", nil, http.StatusForbidden)
	r.refused(t, "ada@example.com", http.MethodGet, "/admin/gitops/status", nil, http.StatusForbidden)
}

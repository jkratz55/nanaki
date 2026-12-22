package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
	"github.com/jkratz55/nanaki/internal/secret"
)

func TestCreateClusterToken(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster, other := createCluster(t, store, "one"), createCluster(t, store, "two")
	var token secret.Value
	var id string
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		row, created, err := CreateClusterToken(t.Context(), tx, by, cluster.ID, "Agent")
		token, id = created, row.ID
		return err
	}))
	assert.Regexp(t, `^nnk_[A-Za-z0-9_-]{43}$`, token.Reveal())

	rows, err := store.ListClusterTokens(t.Context(), cluster.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, HashClusterToken(token), rows[0].ClusterToken.TokenHash)
	assert.Nil(t, rows[0].ClusterToken.RevokedAt)

	revoke := func(clusterID string) error {
		return store.WithTx(t.Context(), func(tx *db.Tx) error { return RevokeClusterToken(t.Context(), tx, by, clusterID, id) })
	}
	requireProblem(t, revoke(other.ID), problem.CodeNotFound)
	require.NoError(t, revoke(cluster.ID))
	require.NoError(t, revoke(cluster.ID), "again")
	rows, err = store.ListClusterTokens(t.Context(), cluster.ID)
	require.NoError(t, err)
	assert.NotNil(t, rows[0].ClusterToken.RevokedAt)

	actions := auditActions(t, store)
	assert.Equal(t, []string{"cluster_token.create", "cluster_token.revoke"}, actions[2:])
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	var log json.RawMessage
	require.NoError(t, connection.QueryRow(t.Context(), `SELECT json_agg(audit_log) FROM audit_log`).Scan(&log))
	assert.NotContains(t, string(log), strings.TrimPrefix(token.Reveal(), tokenPrefix))
}

func TestCreateClusterToken_NeedsADescription(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster := createCluster(t, store, "one")
	err := store.WithTx(t.Context(), func(tx *db.Tx) error {
		_, _, err := CreateClusterToken(t.Context(), tx, by, cluster.ID, "")
		return err
	})
	requireProblem(t, err, problem.CodeInvalid, "description required")
}

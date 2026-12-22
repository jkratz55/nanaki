package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
	"github.com/jkratz55/nanaki/internal/secret"
)

// tokenPrefix lets people and secret scanners recognise a token.
const tokenPrefix = "nnk_"

// HashClusterToken returns what the database stores instead of a token.
func HashClusterToken(token secret.Value) []byte {
	sum := sha256.Sum256([]byte(token.Reveal()))
	return sum[:]
}

// CreateClusterToken creates a token with which the cluster's Agent can connect. It is
// returned here and never again.
func CreateClusterToken(
	ctx context.Context, tx *db.Tx, by audit.Source, clusterID, description string,
) (dbgen.ClusterToken, secret.Value, error) {
	cluster, err := lockCluster(ctx, tx, clusterID)
	if err != nil {
		return dbgen.ClusterToken{}, secret.Value{}, err
	}
	e := edit.Create()
	e.RequireLine("description", description, maxDescriptionLength)
	if err := e.Err(); err != nil {
		return dbgen.ClusterToken{}, secret.Value{}, err
	}
	random := make([]byte, 32)
	_, _ = rand.Read(random) // Never fails; it would end the process instead.
	token := secret.New(tokenPrefix + base64.RawURLEncoding.EncodeToString(random))

	params := dbgen.InsertClusterTokenParams{
		ID: naming.NewID(), ClusterID: clusterID, TokenHash: HashClusterToken(token), Description: description,
	}
	if by.Actor.UserID != "" {
		params.CreatedBy = &by.Actor.UserID
	}
	row, err := tx.InsertClusterToken(ctx, params)
	if err != nil {
		return dbgen.ClusterToken{}, secret.Value{}, err
	}
	if err := recordToken(ctx, tx, by, "cluster_token.create", cluster, row); err != nil {
		return dbgen.ClusterToken{}, secret.Value{}, err
	}
	return row, token, nil
}

// RevokeClusterToken makes a token useless. Revoking it again does nothing. The hub
// ends the connection of an Agent that uses it.
func RevokeClusterToken(ctx context.Context, tx *db.Tx, by audit.Source, clusterID, tokenID string) error {
	cluster, err := lockCluster(ctx, tx, clusterID)
	if err != nil {
		return err
	}
	row, err := tx.RevokeClusterToken(ctx, dbgen.RevokeClusterTokenParams{ID: tokenID, ClusterID: clusterID})
	if errors.Is(err, pgx.ErrNoRows) {
		exists, err := tx.ClusterTokenExists(ctx, dbgen.ClusterTokenExistsParams{ID: tokenID, ClusterID: clusterID})
		if err == nil && !exists {
			err = problem.NotFound("token")
		}
		return err
	}
	if err != nil {
		return err
	}
	return recordToken(ctx, tx, by, "cluster_token.revoke", cluster, row)
}

func recordToken(
	ctx context.Context, tx *db.Tx, by audit.Source, action string, cluster dbgen.Cluster, token dbgen.ClusterToken,
) error {
	return recordCluster(ctx, tx, by, action, cluster,
		audit.Value("tokenId", token.ID), audit.Value("description", token.Description))
}

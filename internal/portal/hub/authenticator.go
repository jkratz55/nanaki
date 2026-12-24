package hub

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/secret"
)

// errUnauthenticated is the answer to every bad token. It does not say what is wrong
// with it.
var errUnauthenticated = status.Error(codes.Unauthenticated, "the cluster token is missing, unknown or revoked")

// errTryAgain is the answer if the Portal cannot do its part.
var errTryAgain = status.Error(codes.Unavailable, "the Portal has a problem; try again later")

// agent is who has connected, according to the token.
type agent struct {
	clusterID   string
	clusterName string
	tokenID     string
	address     *netip.Addr // nil if it is not known
}

// whyReplaced returns why a connection of the agent is no longer the cluster's current one.
// Usually there is a newer one, but the cluster may also have been deleted a moment ago.
func (a agent) whyReplaced(ctx context.Context, tx *db.Tx) error {
	_, err := tx.IsClusterConnected(ctx, dbgen.IsClusterConnectedParams{ID: a.clusterID, TokenID: a.tokenID})
	if errors.Is(err, pgx.ErrNoRows) {
		return endRevoked
	}
	if err != nil {
		return err
	}
	return endSuperseded
}

// recordTakeover writes to the audit log if the agent takes the place of another process that
// seems to be connected still. Either there are two Agents, or the token was stolen. An
// Agent that merely connects again has the same session ID as before (SPEC §17.2).
func (a agent) recordTakeover(ctx context.Context, tx *db.Tx, before dbgen.Cluster, sessionID string) error {
	if !before.Connected || before.SessionID == nil || *before.SessionID == sessionID {
		return nil
	}
	entry := audit.Source{Actor: audit.System}.Entry("cluster.session_replaced",
		audit.Target{Type: "cluster", ID: before.ID, Name: before.Name},
		audit.Change("session", *before.SessionID, sessionID),
		audit.Change("address", printAddress(before.ConnectedFrom), printAddress(a.address)))
	entry.ClusterID = before.ID
	return audit.Record(ctx, tx, entry)
}

func printAddress(address *netip.Addr) string {
	if address == nil {
		return "unknown"
	}
	return address.String()
}

// authenticator finds out which cluster a token belongs to (SPEC §13.7.1).
type authenticator struct {
	store  *db.Store
	logger *zap.Logger
}

// identify returns the agent whose token is in the metadata of a call.
func (a *authenticator) identify(ctx context.Context) (agent, error) {
	token, ok := bearerToken(ctx)
	if !ok {
		return agent{}, errUnauthenticated
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	row, err := a.store.GetClusterByToken(ctx, catalog.HashClusterToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return agent{}, errUnauthenticated
	}
	if err == nil {
		err = a.store.TouchClusterToken(ctx, row.TokenID)
	}
	if err != nil {
		a.logger.Error("cannot check a cluster token", zap.Error(err))
		return agent{}, errTryAgain
	}
	return agent{clusterID: row.ClusterID, clusterName: row.ClusterName, tokenID: row.TokenID}, nil
}

// clientAddress returns where a call comes from. A gateway says so in the same header as with
// other requests.
func clientAddress(ctx context.Context, extract echo.IPExtractor) *netip.Addr {
	caller, ok := peer.FromContext(ctx)
	if !ok {
		return nil
	}
	address, err := netip.ParseAddr(extract(&http.Request{
		RemoteAddr: caller.Addr.String(),
		Header:     http.Header{echo.HeaderXForwardedFor: metadata.ValueFromIncomingContext(ctx, "x-forwarded-for")},
	}))
	if err != nil {
		return nil
	}
	address = address.Unmap()
	return &address
}

func bearerToken(ctx context.Context) (secret.Value, bool) {
	headers := metadata.ValueFromIncomingContext(ctx, "authorization")
	if len(headers) != 1 {
		return secret.Value{}, false
	}
	scheme, token, found := strings.Cut(headers[0], " ")
	return secret.New(token), found && strings.EqualFold(scheme, "bearer") && token != ""
}

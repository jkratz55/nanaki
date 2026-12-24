package auth

import (
	"context"
	"encoding/hex"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/secret"
)

// TeamRole is a user's role in a team.
type TeamRole string

// Roles in a team.
const (
	RoleMember TeamRole = "member"
	RoleOwner  TeamRole = "owner"
)

// Method is how a caller has identified themselves.
type Method string

// Methods of identification.
const (
	ViaSession Method = "session" // a browser's cookie
	ViaBearer  Method = "bearer"  // an access token
)

// Identity is a user, as of the start of a request. It is loaded for every request, so
// changes take effect immediately.
type Identity struct {
	UserID  string
	Email   string
	Name    string
	IsAdmin bool
	Teams   map[string]TeamRole // by team ID
	Via     Method
}

func newIdentity(user dbgen.User, teamIDs, roles []string, via Method) Identity {
	teams := make(map[string]TeamRole, len(teamIDs))
	for i, id := range teamIDs {
		teams[id] = TeamRole(roles[i])
	}
	return Identity{
		UserID: user.ID, Email: user.Email, Name: user.DisplayName, IsAdmin: user.IsAdmin, Teams: teams, Via: via,
	}
}

// Caller is who has made a request, and what belongs to their session.
type Caller struct {
	Identity
	CSRFToken secret.Value // empty for bearer tokens
	session   []byte       // key of the session; nil for bearer tokens
}

// Key identifies the session, or the user if there is none.
func (c Caller) Key() string {
	if c.session != nil {
		return "session " + hex.EncodeToString(c.session)
	}
	return "user " + c.UserID
}

// callerKey is the private key under which a Caller is stored in a context.
type callerKey struct{}

// withCaller returns the context for handling a request of caller.
func withCaller(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, caller)
}

// CallerFrom returns the Caller that Authenticator.Middleware has found. There is
// none on routes without it. The context is that of the request.
func CallerFrom(ctx context.Context) (Caller, bool) {
	caller, ok := ctx.Value(callerKey{}).(Caller)
	return caller, ok
}

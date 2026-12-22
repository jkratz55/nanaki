package httpapi

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// originKey is the private key under which the origin of a request is stored.
type originKey struct{}

// withOrigin remembers where the request of c comes from, for the audit log.
func withOrigin(ctx context.Context, c *echo.Context) context.Context {
	origin := audit.NewOrigin(c.Response().Header().Get(echo.HeaderXRequestID), c.RealIP(), c.Request().UserAgent())
	return context.WithValue(ctx, originKey{}, origin)
}

// access decides what the caller of a request may do.
type access struct {
	policy authz.Policy
	store  *db.Store
}

// intent is a change that a caller asks for.
type intent struct {
	permission authz.Action
	resource   authz.Resource
	action     string       // as the audit log calls it
	target     audit.Target // as far as it is known
}

// toRead returns an error unless the caller has the permission.
func (a *access) toRead(ctx context.Context, permission authz.Action, resource authz.Resource) error {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return auth.ErrUnauthenticated
	}
	if err := a.policy.Authorize(caller.Identity, permission, resource); err != nil {
		return a.conceal(caller, resource, err)
	}
	return nil
}

// toReadInstance returns who is calling. Whether there is an instance that the caller may
// not see, they are not told.
func (a *access) toReadInstance(ctx context.Context, resource authz.Resource) (auth.Caller, error) {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return caller, auth.ErrUnauthenticated
	}
	if a.policy.Authorize(caller.Identity, authz.InstanceRead, resource) != nil {
		return caller, problem.NotFound("instance")
	}
	return caller, nil
}

// findInstance returns an instance and who is calling. For an instance that the caller may
// not see, the error is the same as for one that does not exist.
func (a *access) findInstance(ctx context.Context, queries *dbgen.Queries, id string) (dbgen.GetInstanceRow, auth.Caller, error) {
	row, err := queries.GetInstance(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, auth.Caller{}, problem.NotFound("instance")
	}
	if err != nil {
		return row, auth.Caller{}, err
	}
	caller, err := a.toReadInstance(ctx, resourceOf(row.Instance))
	return row, caller, err
}

// resourceOf returns what decides who may do something with an instance.
func resourceOf(instance dbgen.Instance) authz.Resource {
	if instance.TeamID == nil {
		return authz.Resource{}
	}
	return authz.Resource{TeamID: *instance.TeamID}
}

// toChange returns whom the audit log should name for the change. A refusal is
// written to it.
func (a *access) toChange(ctx context.Context, wanted intent) (audit.Source, error) {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return audit.Source{}, auth.ErrUnauthenticated
	}
	origin, _ := ctx.Value(originKey{}).(audit.Origin)
	by := audit.Source{Actor: audit.Actor{UserID: caller.UserID, Email: caller.Email}, Origin: origin}
	refused := a.policy.Authorize(caller.Identity, wanted.permission, wanted.resource)
	if refused == nil {
		return by, nil
	}
	entry := by.Entry(wanted.action, wanted.target)
	entry.TeamID = wanted.resource.TeamID
	if err := audit.RecordFailure(ctx, a.store, entry, audit.Denied); err != nil {
		return by, err
	}
	return by, a.conceal(caller, wanted.resource, refused)
}

// conceal does not tell callers that a team exists which they may not see.
func (a *access) conceal(caller auth.Caller, resource authz.Resource, refused error) error {
	if resource.TeamID != "" && a.policy.Authorize(caller.Identity, authz.TeamRead, resource) != nil {
		return problem.NotFound("team")
	}
	return refused
}

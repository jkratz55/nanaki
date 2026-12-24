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
	// The instance that it is about, and its cluster. Empty if there is none.
	instanceID, clusterID string
	// Whoever may not even read the resource is told that there is no such thing. The defaults
	// are TeamRead and "team".
	read authz.Action
	noun string
}

// onInstance returns the intent to change something about an instance.
func onInstance(instance dbgen.Instance, permission authz.Action, action string) intent {
	return intent{
		permission: permission, resource: resourceOf(instance), action: action,
		target:     audit.Target{Type: "instance", ID: instance.ID, Name: instance.Name},
		instanceID: instance.ID, clusterID: instance.ClusterID, read: authz.InstanceRead, noun: "instance",
	}
}

// entry returns what the audit log should say about it.
func (i intent) entry(by audit.Source) audit.Entry {
	entry := by.Entry(i.action, i.target)
	entry.InstanceID, entry.ClusterID, entry.TeamID = i.instanceID, i.clusterID, i.resource.TeamID
	return entry
}

// toRead returns an error unless the caller has the permission.
func (a *access) toRead(ctx context.Context, permission authz.Action, resource authz.Resource) error {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return auth.ErrUnauthenticated
	}
	if err := a.policy.Authorize(caller.Identity, permission, resource); err != nil {
		return a.conceal(caller, intent{resource: resource}, err)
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

// getInstance returns an instance for a handler that calls toChange next, which tells callers
// who may not see it that it does not exist. findInstance would do so before the attempt is on
// record.
func (a *access) getInstance(ctx context.Context, id string) (dbgen.GetInstanceRow, error) {
	row, err := a.store.GetInstance(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = problem.NotFound("instance")
	}
	return row, err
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
	if err := audit.RecordFailure(ctx, a.store, wanted.entry(by), audit.Denied); err != nil {
		return by, err
	}
	return by, a.conceal(caller, wanted, refused)
}

// conceal does not tell callers that something exists which they may not see.
func (a *access) conceal(caller auth.Caller, wanted intent, refused error) error {
	if wanted.read == "" {
		wanted.read, wanted.noun = authz.TeamRead, "team"
		if wanted.resource.TeamID == "" {
			return refused // It is not about a team.
		}
	}
	if a.policy.Authorize(caller.Identity, wanted.read, wanted.resource) != nil {
		return problem.NotFound(wanted.noun)
	}
	return refused
}

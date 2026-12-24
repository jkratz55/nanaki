package httpapi

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// changeRequestsHandler shows change requests and records what people decide about them
// (SPEC §14.7).
type changeRequestsHandler struct {
	store             *db.Store
	access            *access
	provisioner       *instances.Provisioner
	applyWarningAfter time.Duration
	clock             clock.Clock
}

// ListChangeRequests returns one page of the change requests that the caller may see.
func (h *changeRequestsHandler) ListChangeRequests(
	ctx context.Context, request apigen.ListChangeRequestsRequestObject,
) (apigen.ListChangeRequestsResponseObject, error) {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	page := newPaging(request.Params.Page, request.Params.PageSize)
	list := apigen.ListChangeRequests200JSONResponse{Page: page.number, PageSize: page.size, Items: []apigen.ChangeRequest{}}
	filter, isPossible := h.filter(caller, request.Params)
	if !isPossible {
		return list, nil
	}
	filter.Skip, filter.MaxRows = int32(page.skip()), int32(page.size) //nolint:gosec // The contract limits both.
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		total, err := queries.CountChangeRequests(ctx, dbgen.CountChangeRequestsParams{
			Everything: filter.Everything, ViewerTeams: filter.ViewerTeams, Statuses: filter.Statuses, InstanceID: filter.InstanceID,
			TeamID: filter.TeamID, EnvironmentID: filter.EnvironmentID, RequestedBy: filter.RequestedBy, Approvable: filter.Approvable,
			NotRequestedBy: filter.NotRequestedBy,
		})
		if err != nil {
			return err
		}
		list.Total = int(total)
		rows, err := queries.ListChangeRequests(ctx, filter)
		if err != nil {
			return err
		}
		for _, row := range rows {
			view, err := h.render(changeRequestView{dbgen.GetChangeRequestRow(row)}, caller)
			if err != nil {
				return err
			}
			list.Items = append(list.Items, view)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// filter returns false if nothing can match.
func (h *changeRequestsHandler) filter(
	caller auth.Caller, params apigen.ListChangeRequestsParams,
) (filter dbgen.ListChangeRequestsParams, isPossible bool) {
	filter = dbgen.ListChangeRequestsParams{
		Everything: caller.IsAdmin, ViewerTeams: slices.Collect(maps.Keys(caller.Teams)), InstanceID: optionalID(params.InstanceID),
		TeamID: optionalID(params.TeamID), EnvironmentID: optionalID(params.EnvironmentID),
		OldestFirst: orZero(params.Sort) == apigen.ListChangeRequestsParamsSortCreatedAt, Approvable: orZero(params.NeedsApproval),
	}
	if params.Status != nil {
		filter.Statuses = convert(*params.Status, func(status apigen.ChangeRequestStatus) string { return string(status) })
	}
	if orZero(params.RequestedByMe) {
		filter.RequestedBy = &caller.UserID
	}
	if !filter.Approvable {
		return filter, true
	}
	mayApprove := func(requester string) bool {
		return h.access.policy.Authorize(caller.Identity, authz.ChangeApprove, authz.Resource{RequesterID: requester}) == nil
	}
	if !mayApprove(caller.UserID) {
		filter.NotRequestedBy = &caller.UserID
	}
	return filter, mayApprove("")
}

func (h *changeRequestsHandler) render(view changeRequestView, caller auth.Caller) (apigen.ChangeRequest, error) {
	return view.render(h.access.policy, caller, func(mergedAt time.Time) bool {
		return h.clock.Now().Sub(mergedAt) > h.applyWarningAfter
	})
}

// find returns a change request and who is calling. For one that the caller may not see,
// the error is the same as for one that does not exist.
func (h *changeRequestsHandler) find(ctx context.Context, queries *dbgen.Queries, id string) (changeRequestView, auth.Caller, error) {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return changeRequestView{}, caller, auth.ErrUnauthenticated
	}
	row, err := queries.GetChangeRequest(ctx, id)
	view := changeRequestView{row}
	if errors.Is(err, pgx.ErrNoRows) || err == nil && h.access.policy.Authorize(caller.Identity, authz.ChangeRead, view.resource()) != nil {
		return view, caller, problem.NotFound("change request")
	}
	return view, caller, err
}

func (h *changeRequestsHandler) read(ctx context.Context, queries *dbgen.Queries, id string) (apigen.ChangeRequest, error) {
	view, caller, err := h.find(ctx, queries, id)
	if err != nil {
		return apigen.ChangeRequest{}, err
	}
	return h.render(view, caller)
}

// GetChangeRequest returns a change request.
func (h *changeRequestsHandler) GetChangeRequest(
	ctx context.Context, request apigen.GetChangeRequestRequestObject,
) (apigen.GetChangeRequestResponseObject, error) {
	view, err := h.read(ctx, h.store.Queries, request.ID.String())
	if err != nil {
		return nil, err
	}
	return apigen.GetChangeRequest200JSONResponse{ChangeRequestResponseJSONResponse: apigen.ChangeRequestResponseJSONResponse(view)}, nil
}

// decision is one of the things that people can do about a change request. It returns the
// ID of the change request to show.
type decision func(tx *db.Tx, by audit.Source, view changeRequestView, caller auth.Caller) (string, error)

// condition is something else that a decision depends on. Whether the caller may do something has
// to be found out here and not in the decision: a refusal is recorded with a connection of its own
// (SPEC §13.14). If the requests that wait for one held all the others, none would go on.
type condition func(ctx context.Context, view changeRequestView) error

// decide carries out a decision for which the caller needs the permission.
func (h *changeRequestsHandler) decide(
	ctx context.Context, id uuid.UUID, permission authz.Action, carryOut decision, conditions ...condition,
) (apigen.ChangeRequestResponseJSONResponse, error) {
	row, err := h.store.GetChangeRequest(ctx, id.String())
	if errors.Is(err, pgx.ErrNoRows) {
		err = problem.NotFound("change request")
	}
	if err != nil {
		return apigen.ChangeRequestResponseJSONResponse{}, err
	}
	view := changeRequestView{row}
	caller, _ := auth.CallerFrom(ctx) // toChange makes sure that there is one.
	wanted := intentAbout(view, permission)
	by, err := h.access.toChange(ctx, wanted)
	if err != nil {
		return apigen.ChangeRequestResponseJSONResponse{}, err
	}
	for _, check := range conditions {
		if err := check(ctx, view); err != nil {
			return apigen.ChangeRequestResponseJSONResponse{}, err
		}
	}
	return db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.ChangeRequestResponseJSONResponse, error) {
		result, err := carryOut(tx, by, view, caller)
		if err != nil {
			return apigen.ChangeRequestResponseJSONResponse{}, err
		}
		change, err := h.read(ctx, tx.Queries, result)
		return apigen.ChangeRequestResponseJSONResponse(change), err
	})
}

func intentAbout(view changeRequestView, permission authz.Action) intent {
	wanted := onInstance(view.Instance, permission, string(permission))
	wanted.resource, wanted.read, wanted.noun = view.resource(), authz.ChangeRead, "change request"
	wanted.target = audit.Target{Type: "change_request", ID: view.ChangeRequest.ID, Name: view.Instance.Name}
	return wanted
}

// ApproveChangeRequest lets the change request be merged.
func (h *changeRequestsHandler) ApproveChangeRequest(
	ctx context.Context, request apigen.ApproveChangeRequestRequestObject,
) (apigen.ApproveChangeRequestResponseObject, error) {
	view, err := h.decide(ctx, request.ID, authz.ChangeApprove,
		func(tx *db.Tx, by audit.Source, view changeRequestView, _ auth.Caller) (string, error) {
			return view.ChangeRequest.ID, newDecision(view, orZero(request.Body.Comment)).Approve(ctx, tx, by)
		})
	if err != nil {
		return nil, err
	}
	return apigen.ApproveChangeRequest200JSONResponse{ChangeRequestResponseJSONResponse: view}, nil
}

func newDecision(view changeRequestView, comment string) gitops.Decision {
	return gitops.Decision{Change: view.ChangeRequest, Instance: view.Instance, Comment: comment}
}

// RejectChangeRequest makes sure that the change request is not merged.
func (h *changeRequestsHandler) RejectChangeRequest(
	ctx context.Context, request apigen.RejectChangeRequestRequestObject,
) (apigen.RejectChangeRequestResponseObject, error) {
	view, err := h.decide(ctx, request.ID, authz.ChangeReject,
		func(tx *db.Tx, by audit.Source, view changeRequestView, _ auth.Caller) (string, error) {
			return view.ChangeRequest.ID, newDecision(view, request.Body.Comment).Reject(ctx, tx, by)
		})
	if err != nil {
		return nil, err
	}
	return apigen.RejectChangeRequest200JSONResponse{ChangeRequestResponseJSONResponse: view}, nil
}

// CancelChangeRequest withdraws the change request.
func (h *changeRequestsHandler) CancelChangeRequest(
	ctx context.Context, request apigen.CancelChangeRequestRequestObject,
) (apigen.CancelChangeRequestResponseObject, error) {
	view, err := h.decide(ctx, request.ID, authz.ChangeCancel,
		func(tx *db.Tx, by audit.Source, view changeRequestView, _ auth.Caller) (string, error) {
			return view.ChangeRequest.ID, newDecision(view, "").Cancel(ctx, tx, by)
		})
	if err != nil {
		return nil, err
	}
	return apigen.CancelChangeRequest200JSONResponse{ChangeRequestResponseJSONResponse: view}, nil
}

// RetryChangeRequest submits a failed change request again. The answer is the new one.
func (h *changeRequestsHandler) RetryChangeRequest(
	ctx context.Context, request apigen.RetryChangeRequestRequestObject,
) (apigen.RetryChangeRequestResponseObject, error) {
	view, err := h.decide(ctx, request.ID, authz.ChangeRetry,
		func(tx *db.Tx, by audit.Source, view changeRequestView, caller auth.Caller) (string, error) {
			submission, err := h.provisioner.Retry(ctx, tx, by, view.ChangeRequest, caller.IsAdmin)
			return submission.ChangeID, err
		}, h.requireNewOwner)
	if err != nil {
		return nil, err
	}
	return apigen.RetryChangeRequest202JSONResponse{ChangeRequestResponseJSONResponse: view}, nil
}

// requireNewOwner applies the rule of UpdateInstance for giving an instance to another team
// to whoever tries that again.
func (h *changeRequestsHandler) requireNewOwner(ctx context.Context, view changeRequestView) error {
	change := view.ChangeRequest
	if change.SpecBefore == nil || change.SpecAfter == nil || change.SpecBefore.Team == change.SpecAfter.Team {
		return nil
	}
	team, err := h.store.FindTeam(ctx, change.SpecAfter.Team)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem.NotFound("team")
	}
	if err != nil {
		return err
	}
	wanted := intentAbout(view, authz.ChangeRetry)
	wanted.permission, wanted.resource, wanted.read = authz.InstanceCreate, authz.Resource{TeamID: team.ID}, ""
	_, err = h.access.toChange(ctx, wanted)
	return err
}

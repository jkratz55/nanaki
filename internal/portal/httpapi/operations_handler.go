package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/operations"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// operationsHandler has things done to instances (SPEC §14.6).
type operationsHandler struct {
	store    *db.Store
	access   *access
	events   *events.Broker
	stopping <-chan struct{} // closed when this replica stops
}

// CreateOperation puts an operation into the queue.
func (h *operationsHandler) CreateOperation(
	ctx context.Context, request apigen.CreateOperationRequestObject,
) (apigen.CreateOperationResponseObject, error) {
	row, err := h.access.getInstance(ctx, request.ID.String())
	if err != nil {
		return nil, err
	}
	kind := engine.Operation(request.Body.Kind)
	wanted := onInstance(row.Instance, authz.InstanceOperate, "operation."+string(kind))
	if kind == engine.OperationRotateCredentials {
		wanted.permission = authz.InstanceRotateCredentials
	}
	by, err := h.access.toChange(ctx, wanted)
	if err != nil {
		return nil, err
	}
	view, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.Operation, error) {
		created, err := operations.Create(ctx, tx, by, row.Instance.ID, operations.Request{
			Kind: kind, Params: newOperationParams(orZero(request.Body.Params)), ConfirmName: orZero(request.Body.ConfirmName),
		})
		if err != nil {
			return apigen.Operation{}, err
		}
		stored, err := tx.GetOperation(ctx, created.ID)
		if err != nil {
			return apigen.Operation{}, err
		}
		return newOperation(stored)
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateOperation202JSONResponse(view), nil
}

func newOperationParams(given apigen.OperationParams) operations.Params {
	return operations.Params{
		DB: given.DB, Diagnostic: engine.Diagnostic(orZero(given.Diagnostic)), DiagnosticParams: engine.DiagnosticParams{
			Pod: orZero(given.Pod), Count: given.Count, Event: orZero(given.Event),
			Container: orZero(given.Container), TailLines: given.TailLines, Previous: given.Previous,
		},
	}
}

// ListInstanceOperations returns one page of what was done to an instance.
func (h *operationsHandler) ListInstanceOperations(
	ctx context.Context, request apigen.ListInstanceOperationsRequestObject,
) (apigen.ListInstanceOperationsResponseObject, error) {
	page := newPaging(request.Params.Page, request.Params.PageSize)
	list := apigen.ListInstanceOperations200JSONResponse{Page: page.number, PageSize: page.size, Items: []apigen.Operation{}}
	filter := dbgen.ListOperationsParams{
		InstanceID: request.ID.String(), Kind: (*string)(request.Params.Kind), Status: (*string)(request.Params.Status),
		Skip: int32(page.skip()), MaxRows: int32(page.size), //nolint:gosec // The contract limits both.
	}
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		if _, _, err := h.access.findInstance(ctx, queries, filter.InstanceID); err != nil {
			return err
		}
		total, err := queries.CountOperations(ctx, dbgen.CountOperationsParams{
			InstanceID: filter.InstanceID, Kind: filter.Kind, Status: filter.Status,
		})
		if err != nil {
			return err
		}
		list.Total = int(total)
		rows, err := queries.ListOperations(ctx, filter)
		if err != nil {
			return err
		}
		for _, row := range rows {
			view, err := newOperation(withoutResult(row))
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

// GetOperation returns an operation, if requested as soon as it has ended.
func (h *operationsHandler) GetOperation(
	ctx context.Context, request apigen.GetOperationRequestObject,
) (apigen.GetOperationResponseObject, error) {
	id := request.ID.String()
	row, err := h.findOperation(ctx, id)
	if err != nil {
		return nil, err
	}
	if wait := orZero(request.Params.Wait); wait > 0 {
		if row, err = h.await(ctx, id, time.Duration(wait)*time.Second); err != nil {
			return nil, err
		}
	}
	view, err := newOperation(row)
	if err != nil {
		return nil, err
	}
	return apigen.GetOperation200JSONResponse(view), nil
}

// findOperation returns an operation that the caller may see.
func (h *operationsHandler) findOperation(ctx context.Context, id string) (dbgen.GetOperationRow, error) {
	row, err := h.store.GetOperation(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, problem.NotFound("operation")
	}
	if err != nil {
		return row, err
	}
	_, _, err = h.access.findInstance(ctx, h.store.Queries, row.Operation.InstanceID)
	if found, ok := errors.AsType[*problem.Error](err); ok && found.Code == problem.CodeNotFound {
		err = problem.NotFound("operation")
	}
	return row, err
}

// await returns an operation when it has ended or the time is up. It is up early if this
// replica stops, and the client can then ask another one.
func (h *operationsHandler) await(ctx context.Context, id string, limit time.Duration) (dbgen.GetOperationRow, error) {
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	for {
		// In this order, so that no change goes unnoticed.
		subscription := h.events.Subscribe()
		row, err := h.store.GetOperation(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = problem.NotFound("operation")
		}
		if err != nil || operations.Status(row.Operation.Status).IsFinal() {
			subscription.Close()
			return row, err
		}
		isTimeUp := h.awaitChange(ctx, subscription, id, timeout.C)
		subscription.Close()
		if isTimeUp {
			return row, nil // Also if the client has gone away, which is no error.
		}
	}
}

// awaitChange returns when the operation may have changed, or with true if the time is up.
func (h *operationsHandler) awaitChange(
	ctx context.Context, subscription *events.Subscription, id string, timeout <-chan time.Time,
) (isTimeUp bool) {
	for {
		select {
		case <-ctx.Done():
			return true
		case <-h.stopping:
			return true
		case <-timeout:
			return true
		case event, isOpen := <-subscription.Events():
			if !isOpen || event.Type == events.Resync || event.Type == events.OperationUpdated && event.ID == id {
				return false
			}
		}
	}
}

// withoutResult returns the entry of a list as if it had been read by itself.
func withoutResult(row dbgen.ListOperationsRow) dbgen.GetOperationRow {
	return dbgen.GetOperationRow{
		Operation: dbgen.Operation{
			ID: row.ID, InstanceID: row.InstanceID, Kind: row.Kind, Params: row.Params, Status: row.Status, ErrorCode: row.ErrorCode,
			ErrorMessage: row.ErrorMessage, Progress: row.Progress, RequestedBy: row.RequestedBy, Deadline: row.Deadline,
			CreatedAt: row.CreatedAt, StartedAt: row.StartedAt, FinishedAt: row.FinishedAt,
		},
		RequesterEmail: row.RequesterEmail, RequesterName: row.RequesterName,
	}
}

func newOperation(row dbgen.GetOperationRow) (apigen.Operation, error) {
	operation := row.Operation
	view := apigen.Operation{
		ID: parseID(operation.ID), InstanceID: parseID(operation.InstanceID), Kind: apigen.OperationKind(operation.Kind),
		Status: apigen.OperationStatus(operation.Status), ErrorCode: operation.ErrorCode, ErrorMessage: operation.ErrorMessage,
		CreatedAt: operation.CreatedAt, StartedAt: operation.StartedAt, FinishedAt: operation.FinishedAt, Deadline: operation.Deadline,
	}
	if operation.RequestedBy != nil {
		view.RequestedBy = &apigen.UserRef{ID: parseID(*operation.RequestedBy), Email: orZero(row.RequesterEmail), Name: orZero(row.RequesterName)}
	}
	if err := errors.Join(json.Unmarshal(operation.Params, &view.Params), json.Unmarshal(operation.Progress, &view.Progress)); err != nil {
		return view, err
	}
	if operation.Result == nil {
		return view, nil
	}
	view.Result = &apigen.OperationResult{}
	return view, json.Unmarshal(operation.Result, view.Result)
}

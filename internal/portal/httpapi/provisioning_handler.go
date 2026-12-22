package httpapi

import (
	"context"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// provisioningHandler takes requests to create, change and delete instances (SPEC §14.4).
// It only records them. The GitOps worker does the rest.
type provisioningHandler struct {
	store       *db.Store
	access      *access
	provisioner *instances.Provisioner
	instances   *instancesHandler
	changes     *changeRequestsHandler
}

// ValidateNewInstance says what would become of a request for an instance.
func (h *provisioningHandler) ValidateNewInstance(
	ctx context.Context, request apigen.ValidateNewInstanceRequestObject,
) (apigen.ValidateNewInstanceResponseObject, error) {
	if err := h.access.toRead(ctx, authz.InstanceCreate, authz.Resource{TeamID: request.Body.TeamID.String()}); err != nil {
		return nil, err
	}
	var preview instances.Preview
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) (err error) {
		preview, err = h.provisioner.PreviewNew(ctx, queries, newInstanceRequest(*request.Body))
		return err
	})
	if err != nil {
		return nil, err
	}
	return apigen.ValidateNewInstance200JSONResponse(newValidationResult(preview)), nil
}

// CreateInstance requests an instance.
func (h *provisioningHandler) CreateInstance(
	ctx context.Context, request apigen.CreateInstanceRequestObject,
) (apigen.CreateInstanceResponseObject, error) {
	by, err := h.access.toChange(ctx, intent{
		permission: authz.InstanceCreate, resource: authz.Resource{TeamID: request.Body.TeamID.String()},
		action: "instance.create", target: audit.Target{Type: "instance", Name: request.Body.Name},
	})
	if err != nil {
		return nil, err
	}
	change, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.InstanceChange, error) {
		submission, err := h.provisioner.Create(ctx, tx, by, newInstanceRequest(*request.Body))
		if err != nil {
			return apigen.InstanceChange{}, err
		}
		return h.readSubmission(ctx, tx.Queries, submission)
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateInstance202JSONResponse(change), nil
}

func (h *provisioningHandler) readSubmission(
	ctx context.Context, queries *dbgen.Queries, submission instances.Submission,
) (apigen.InstanceChange, error) {
	change := apigen.InstanceChange{Warnings: convert(submission.Warnings, newWarning)}
	var err error
	if change.Instance, err = h.instances.readInstance(ctx, queries, submission.InstanceID); err != nil || submission.ChangeID == "" {
		return change, err
	}
	request, err := h.changes.read(ctx, queries, submission.ChangeID)
	change.ChangeRequest = &request
	return change, err
}

// ValidateInstanceUpdate says what would become of a request to change an instance.
func (h *provisioningHandler) ValidateInstanceUpdate(
	ctx context.Context, request apigen.ValidateInstanceUpdateRequestObject,
) (apigen.ValidateInstanceUpdateResponseObject, error) {
	var preview instances.Preview
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		row, caller, err := h.access.findInstance(ctx, queries, request.ID.String())
		if err != nil {
			return err
		}
		if err := h.access.toRead(ctx, authz.InstanceUpdate, resourceOf(row.Instance)); err != nil {
			return err
		}
		if resource, isMoved := newOwner(row.Instance, *request.Body); isMoved {
			if err := h.access.toRead(ctx, authz.InstanceCreate, resource); err != nil {
				return err
			}
		}
		preview, err = h.provisioner.PreviewChange(ctx, queries, row.Instance.ID, newChange(*request.Body, caller))
		return err
	})
	if err != nil {
		return nil, err
	}
	return apigen.ValidateInstanceUpdate200JSONResponse(newValidationResult(preview)), nil
}

// UpdateInstance requests a change of an instance.
func (h *provisioningHandler) UpdateInstance(
	ctx context.Context, request apigen.UpdateInstanceRequestObject,
) (apigen.UpdateInstanceResponseObject, error) {
	row, caller, err := h.access.findInstance(ctx, h.store.Queries, request.ID.String())
	if err != nil {
		return nil, err
	}
	wanted := intent{
		permission: authz.InstanceUpdate, resource: resourceOf(row.Instance), action: "instance.update", target: targetOf(row.Instance),
	}
	by, err := h.access.toChange(ctx, wanted)
	if err != nil {
		return nil, err
	}
	// Nobody can give an instance to a team for which they could not create one.
	if resource, isMoved := newOwner(row.Instance, *request.Body); isMoved {
		wanted.permission, wanted.resource = authz.InstanceCreate, resource
		if _, err := h.access.toChange(ctx, wanted); err != nil {
			return nil, err
		}
	}
	change, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.InstanceChange, error) {
		submission, err := h.provisioner.Update(ctx, tx, by, row.Instance, orZero(request.Params.IfMatch), newChange(*request.Body, caller))
		if err != nil {
			return apigen.InstanceChange{}, err
		}
		return h.readSubmission(ctx, tx.Queries, submission)
	})
	if err != nil {
		return nil, err
	}
	if change.ChangeRequest == nil {
		return apigen.UpdateInstance200JSONResponse(change), nil
	}
	return apigen.UpdateInstance202JSONResponse(change), nil
}

func targetOf(instance dbgen.Instance) audit.Target {
	return audit.Target{Type: "instance", ID: instance.ID, Name: instance.Name}
}

// newOwner returns the team that an instance is to be given to, if there is one.
func newOwner(instance dbgen.Instance, body apigen.UpdateInstanceRequest) (authz.Resource, bool) {
	if body.TeamID == nil || body.TeamID.String() == orZero(instance.TeamID) {
		return authz.Resource{}, false
	}
	return authz.Resource{TeamID: body.TeamID.String()}, true
}

// DeleteInstance requests that an instance is deleted.
func (h *provisioningHandler) DeleteInstance(
	ctx context.Context, request apigen.DeleteInstanceRequestObject,
) (apigen.DeleteInstanceResponseObject, error) {
	row, _, err := h.access.findInstance(ctx, h.store.Queries, request.ID.String())
	if err != nil {
		return nil, err
	}
	by, err := h.access.toChange(ctx, intent{
		permission: authz.InstanceDelete, resource: resourceOf(row.Instance), action: "instance.delete", target: targetOf(row.Instance),
	})
	if err != nil {
		return nil, err
	}
	change, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.ChangeRequest, error) {
		submission, err := h.provisioner.Delete(ctx, tx, by, row.Instance.ID, request.Body.ConfirmName, orZero(request.Body.Reason))
		if err != nil {
			return apigen.ChangeRequest{}, err
		}
		return h.changes.read(ctx, tx.Queries, submission.ChangeID)
	})
	if err != nil {
		return nil, err
	}
	return apigen.DeleteInstance202JSONResponse{ChangeRequest: change}, nil
}

// AssignInstance sets the owner of an instance that Nanaki does not manage.
func (h *provisioningHandler) AssignInstance(
	ctx context.Context, request apigen.AssignInstanceRequestObject,
) (apigen.AssignInstanceResponseObject, error) {
	row, _, err := h.access.findInstance(ctx, h.store.Queries, request.ID.String())
	if err != nil {
		return nil, err
	}
	by, err := h.access.toChange(ctx, intent{
		permission: authz.InstanceAssignTeam, resource: resourceOf(row.Instance), action: string(authz.InstanceAssignTeam),
		target: targetOf(row.Instance),
	})
	if err != nil {
		return nil, err
	}
	detail, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.InstanceDetail, error) {
		err := instances.Assign(ctx, tx, by, row.Instance.ID, instances.Assignment{
			TeamID: nullableID(request.Body.TeamID), CostCenterID: nullableID(request.Body.CostCenterID),
		})
		if err != nil {
			return apigen.InstanceDetail{}, err
		}
		return h.instances.readInstance(ctx, tx.Queries, row.Instance.ID)
	})
	if err != nil {
		return nil, err
	}
	return apigen.AssignInstance200JSONResponse(detail), nil
}

// nullableID keeps the difference between null and not specified.
func nullableID(id nullable.Nullable[uuid.UUID]) nullable.Nullable[string] {
	value, err := id.Get()
	switch {
	case err == nil:
		return nullable.NewNullableWithValue(value.String())
	case id.IsNull():
		return nullable.NewNullNullable[string]()
	default:
		return nullable.Nullable[string]{}
	}
}

func newInstanceRequest(body apigen.CreateInstanceRequest) instances.NewInstance {
	request := instances.NewInstance{
		Engine: instancespec.Engine(body.Engine), Name: body.Name, EnvironmentID: body.EnvironmentID.String(), TeamID: body.TeamID.String(),
		CostCenterID: body.CostCenterID.String(), Version: body.Version, MemoryMb: body.MemoryMb, Replicas: body.Replicas,
		TLS: orZero(body.TLS), Config: orZero(body.Config), Reason: orZero(body.Reason),
	}
	if body.Dragonfly != nil {
		request.Dragonfly = &instances.NewDragonfly{Shards: body.Dragonfly.Shards, TieringStorageGb: body.Dragonfly.TieringStorageGb}
		if snapshot := body.Dragonfly.Snapshot; snapshot != nil {
			request.Dragonfly.Snapshot = &instances.NewSnapshot{Cron: snapshot.Cron, StorageGb: snapshot.StorageGb}
		}
	}
	return request
}

// newChange ignores the wish for an older version unless it comes from an administrator.
// Validation then says that this is not possible.
func newChange(body apigen.UpdateInstanceRequest, caller auth.Caller) instances.Change {
	change := instances.Change{
		Version: body.Version, MemoryMb: body.MemoryMb, Replicas: body.Replicas, TLS: body.TLS, TeamID: optionalID(body.TeamID),
		CostCenterID: optionalID(body.CostCenterID), AllowDowngrade: orZero(body.AllowDowngrade) && caller.IsAdmin,
		OverwriteManualEdits: orZero(body.OverwriteManualEdits), AcknowledgeTLSChange: orZero(body.AcknowledgeTLSChange),
		Reason: orZero(body.Reason),
	}
	if body.Config != nil {
		change.Config = new(map[string]string(*body.Config))
	}
	if body.Dragonfly != nil {
		change.Dragonfly = &instances.DragonflyChange{Shards: body.Dragonfly.Shards, SnapshotCron: body.Dragonfly.SnapshotCron}
	}
	return change
}

func newValidationResult(preview instances.Preview) apigen.ValidationResult {
	result := apigen.ValidationResult{
		Valid: len(preview.Fields) == 0, Warnings: convert(preview.Warnings, newWarning),
		Fields: convert(preview.Fields, func(field instancespec.FieldError) apigen.FieldError {
			return apigen.FieldError{Field: field.Field, Code: string(field.Code), Message: field.Message}
		}),
	}
	derived := preview.Derived
	if derived == nil {
		return result
	}
	result.Derived = &apigen.DerivedSpec{
		CPUMillis: derived.CPUMillis, MemoryMb: derived.MemoryMb, MaxMemoryMb: derived.MaxMemoryMb, StorageGbPerPod: derived.StorageGb,
		TieringStorageGbPerPod: derived.TieringStorageGb, TotalPods: derived.Pods + derived.ProxyPods, ProxyPods: derived.ProxyPods,
		Vcpus: derived.VCPUs, MergePolicy: apigen.MergePolicy(derived.MergePolicy), Namespace: derived.Namespace,
		KeyVaultSecretName: derived.KeyVaultSecretName,
		Changes: convert(preview.Consequences, func(consequence instances.Consequence) apigen.Consequence {
			return apigen.Consequence{Code: apigen.ConsequenceCode(consequence.Code), Message: consequence.Message}
		}),
	}
	result.Derived.Endpoints.Primary, result.Derived.Endpoints.ReadOnly = derived.Primary, derived.ReadOnly
	return result
}

func newWarning(warning instances.Warning) apigen.Warning {
	return apigen.Warning{Code: warning.Code, Message: warning.Message}
}

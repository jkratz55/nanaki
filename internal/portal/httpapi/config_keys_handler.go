package httpapi

import (
	"context"
	"slices"

	"github.com/oapi-codegen/nullable"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// configKeysHandler manages the settings that users may change (SPEC §14.9).
type configKeysHandler struct {
	store  *db.Store
	access *access
}

// ListConfigKeys returns one page of the allow-list.
func (h *configKeysHandler) ListConfigKeys(
	ctx context.Context, request apigen.ListConfigKeysRequestObject,
) (apigen.ListConfigKeysResponseObject, error) {
	if err := h.access.toRead(ctx, authz.CatalogManage, authz.Resource{}); err != nil {
		return nil, err
	}
	rows, err := h.store.ListConfigKeys(ctx)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row dbgen.ConfigKey) bool { return !isOfEngine(row.Engine, request.Params.Engine) })
	page := newPaging(request.Params.Page, request.Params.PageSize)
	return apigen.ListConfigKeys200JSONResponse{
		Items: convert(pageOf(page, rows), newConfigKey), Page: page.number, PageSize: page.size, Total: len(rows),
	}, nil
}

func newConfigKey(row dbgen.ConfigKey) apigen.ConfigKey {
	return apigen.ConfigKey{
		ID: parseID(row.ID), Engine: apigen.Engine(row.Engine), Key: row.Key, ValueType: apigen.ConfigValueType(row.ValueType),
		EnumValues: row.EnumValues, Min: row.MinValue, Max: row.MaxValue, Pattern: row.Pattern, Description: row.Description,
		Status: apigen.ConfigKeyStatus(row.Status), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// CreateConfigKey allows a setting.
func (h *configKeysHandler) CreateConfigKey(
	ctx context.Context, request apigen.CreateConfigKeyRequestObject,
) (apigen.CreateConfigKeyResponseObject, error) {
	body := request.Body
	by, err := h.access.toChange(ctx, intent{
		permission: authz.CatalogManage, action: "config_key.create",
		target: audit.Target{Type: "config_key", Name: string(body.Engine) + " " + body.Key},
	})
	if err != nil {
		return nil, err
	}
	row, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.ConfigKey, error) {
		return catalog.CreateConfigKey(ctx, tx, by, catalog.ConfigKeyInput{
			Engine: (*instancespec.Engine)(&body.Engine), Key: &body.Key, ValueType: (*instancespec.ValueType)(&body.ValueType),
			EnumValues: body.EnumValues, Min: ifPresent(body.Min), Max: ifPresent(body.Max), Pattern: ifPresent(body.Pattern),
			Description: body.Description, Status: (*instancespec.Status)(body.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateConfigKey201JSONResponse{
		ConfigKeyResponseJSONResponse: apigen.ConfigKeyResponseJSONResponse(newConfigKey(row)),
	}, nil
}

// ifPresent converts a property for which null and absence mean the same.
func ifPresent[T any](value *T) nullable.Nullable[T] {
	if value == nil {
		return nil
	}
	return nullable.NewNullableWithValue(*value)
}

// UpdateConfigKey changes an entry of the allow-list.
func (h *configKeysHandler) UpdateConfigKey(
	ctx context.Context, request apigen.UpdateConfigKeyRequestObject,
) (apigen.UpdateConfigKeyResponseObject, error) {
	body := request.Body
	by, err := h.access.toChange(ctx, intent{
		permission: authz.CatalogManage, action: "config_key.update",
		target: audit.Target{Type: "config_key", ID: request.ID.String()},
	})
	if err != nil {
		return nil, err
	}
	row, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.ConfigKey, error) {
		return catalog.UpdateConfigKey(ctx, tx, by, request.ID.String(), catalog.ConfigKeyInput{
			Engine: (*instancespec.Engine)(body.Engine), Key: body.Key, ValueType: (*instancespec.ValueType)(body.ValueType),
			EnumValues: body.EnumValues, Min: body.Min, Max: body.Max, Pattern: body.Pattern, Description: body.Description,
			Status: (*instancespec.Status)(body.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateConfigKey200JSONResponse{
		ConfigKeyResponseJSONResponse: apigen.ConfigKeyResponseJSONResponse(newConfigKey(row)),
	}, nil
}

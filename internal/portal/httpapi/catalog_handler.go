package httpapi

import (
	"context"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// catalogHandler shows the catalog to users, who need it to fill in forms (SPEC §14.3).
// Everybody may see it, but not what is only for administrators, such as the names of
// images and storage classes.
type catalogHandler struct {
	store *db.Store
}

// ListCatalogEnvironments returns the environments in which instances can be created.
func (h *catalogHandler) ListCatalogEnvironments(
	ctx context.Context, _ apigen.ListCatalogEnvironmentsRequestObject,
) (apigen.ListCatalogEnvironmentsResponseObject, error) {
	rows, err := h.store.ListEnvironments(ctx, nil)
	if err != nil {
		return nil, err
	}
	items := []apigen.CatalogEnvironment{}
	for _, row := range rows {
		if row.Environment.Active {
			items = append(items, newCatalogEnvironment(row))
		}
	}
	return apigen.ListCatalogEnvironments200JSONResponse{Items: items, Page: 1, PageSize: len(items), Total: len(items)}, nil
}

func newCatalogEnvironment(row dbgen.ListEnvironmentsRow) apigen.CatalogEnvironment {
	settings := row.Environment.Settings
	dragonfly := newEngineLimits(settings.Dragonfly.EngineSettings)
	item := apigen.CatalogEnvironment{
		ID: parseID(row.Environment.ID), Name: row.Environment.Name, DisplayName: row.Environment.DisplayName,
		Production: settings.Production, MergePolicy: apigen.MergePolicy(settings.MergePolicy),
		TLSAvailable: settings.TLS != nil, KeyVaultEnabled: settings.KeyVault != nil,
		Redis: newEngineLimits(settings.Redis.EngineSettings),
		Dragonfly: apigen.DragonflyLimits{
			Enabled: dragonfly.Enabled, Namespace: dragonfly.Namespace,
			MinMemoryMb: dragonfly.MinMemoryMb, MaxMemoryMb: dragonfly.MaxMemoryMb, MemoryStepMb: dragonfly.MemoryStepMb,
			AllowedReplicas: dragonfly.AllowedReplicas, DefaultReplicas: dragonfly.DefaultReplicas,
			MaxShards: settings.Dragonfly.MaxShards, MinMemoryPerShardMb: settings.Dragonfly.MinMemoryPerShardMb,
			TieringEnabled: settings.Dragonfly.TieringEnabled, MaxTieringStorageGb: settings.Dragonfly.MaxTieringStorageGb,
		},
	}
	item.Cluster.ID, item.Cluster.Name = parseID(row.Environment.ClusterID), row.ClusterName
	item.Cluster.Connected = row.ClusterConnected
	return item
}

func newEngineLimits(settings instancespec.EngineSettings) apigen.EngineLimits {
	return apigen.EngineLimits{
		Enabled: settings.Enabled, Namespace: settings.Namespace,
		MinMemoryMb: settings.MinMemoryMb, MaxMemoryMb: settings.MaxMemoryMb, MemoryStepMb: settings.MemoryStepMb,
		AllowedReplicas: settings.AllowedReplicas, DefaultReplicas: settings.DefaultReplicas,
	}
}

// ListCatalogVersions returns the versions that instances may have.
func (h *catalogHandler) ListCatalogVersions(
	ctx context.Context, request apigen.ListCatalogVersionsRequestObject,
) (apigen.ListCatalogVersionsResponseObject, error) {
	rows, err := h.store.ListVersions(ctx)
	if err != nil {
		return nil, err
	}
	catalog.SortVersions(rows)
	items := []apigen.CatalogVersion{}
	for _, row := range rows {
		if row.Status == instancespec.StatusDisabled || !isOfEngine(row.Engine, request.Params.Engine) {
			continue
		}
		items = append(items, apigen.CatalogVersion{
			ID: parseID(row.ID), Engine: apigen.Engine(row.Engine), Version: row.Version, Status: apigen.VersionStatus(row.Status),
			IsDefault: row.IsDefault, Notes: row.Notes, LicenseNote: row.LicenseNote,
		})
	}
	return apigen.ListCatalogVersions200JSONResponse{Items: items, Page: 1, PageSize: len(items), Total: len(items)}, nil
}

// isOfEngine reports whether a filter lets an engine through.
func isOfEngine(engine instancespec.Engine, wanted *apigen.Engine) bool {
	return wanted == nil || string(*wanted) == string(engine)
}

// ListCatalogCostCenters returns the cost centers that instances may have.
func (h *catalogHandler) ListCatalogCostCenters(
	ctx context.Context, _ apigen.ListCatalogCostCentersRequestObject,
) (apigen.ListCatalogCostCentersResponseObject, error) {
	rows, err := h.store.ListCostCenters(ctx)
	if err != nil {
		return nil, err
	}
	items := []apigen.CostCenterRef{}
	for _, row := range rows {
		if row.Active {
			items = append(items, apigen.CostCenterRef{ID: parseID(row.ID), Code: row.Code, Name: row.Name})
		}
	}
	return apigen.ListCatalogCostCenters200JSONResponse{Items: items, Page: 1, PageSize: len(items), Total: len(items)}, nil
}

// ListCatalogConfigKeys returns the settings that users may change.
func (h *catalogHandler) ListCatalogConfigKeys(
	ctx context.Context, request apigen.ListCatalogConfigKeysRequestObject,
) (apigen.ListCatalogConfigKeysResponseObject, error) {
	rows, err := h.store.ListConfigKeys(ctx)
	if err != nil {
		return nil, err
	}
	items := []apigen.CatalogConfigKey{}
	for _, row := range rows {
		if row.Status != instancespec.StatusActive || !isOfEngine(row.Engine, request.Params.Engine) {
			continue
		}
		items = append(items, apigen.CatalogConfigKey{
			Engine: apigen.Engine(row.Engine), Key: row.Key, ValueType: apigen.ConfigValueType(row.ValueType),
			EnumValues: row.EnumValues, Min: row.MinValue, Max: row.MaxValue, Pattern: row.Pattern, Description: row.Description,
		})
	}
	return apigen.ListCatalogConfigKeys200JSONResponse{Items: items, Page: 1, PageSize: len(items), Total: len(items)}, nil
}

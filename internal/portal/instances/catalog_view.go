package instances

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// catalogView is the part of the catalog that one spec refers to. It is read beforehand,
// because validation cannot fail for reasons of the database.
type catalogView struct {
	environment dbgen.Environment
	version     *dbgen.Version // nil if there is no such
	team        *dbgen.Team
	costCenter  *dbgen.CostCenter
	configKeys  map[string]instancespec.ConfigKey // of the spec's engine
}

var _ instancespec.CatalogView = (*catalogView)(nil)

// readCatalog reads what spec refers to. The environment is known already, or is the zero
// value.
func readCatalog(
	ctx context.Context, queries *dbgen.Queries, spec instancespec.InstanceSpec, environment dbgen.Environment,
) (*catalogView, error) {
	view := &catalogView{environment: environment, configKeys: map[string]instancespec.ConfigKey{}}
	var err error
	version, err := queries.FindVersion(ctx, dbgen.FindVersionParams{Engine: spec.Engine, Version: spec.Version})
	if view.version, err = ifFound(version, err); err != nil {
		return nil, err
	}
	team, err := queries.FindTeam(ctx, spec.Team)
	if view.team, err = ifFound(team, err); err != nil {
		return nil, err
	}
	costCenter, err := queries.FindCostCenter(ctx, spec.CostCenter)
	if view.costCenter, err = ifFound(costCenter, err); err != nil {
		return nil, err
	}
	keys, err := queries.ListConfigKeys(ctx)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if key.Engine == spec.Engine {
			view.configKeys[key.Key] = instancespec.ConfigKey{
				Key: key.Key, Type: key.ValueType, EnumValues: key.EnumValues, Min: key.MinValue, Max: key.MaxValue,
				Pattern: value(key.Pattern), Status: key.Status,
			}
		}
	}
	return view, nil
}

// ifFound returns nil if a query has found nothing.
func ifFound[T any](row T, err error) (*T, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // Documented above.
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Environment implements instancespec.CatalogView.
func (v *catalogView) Environment(name string) (settings instancespec.EnvironmentSettings, exists, active bool) {
	exists = v.environment.ID != "" && v.environment.Name == name
	return v.environment.Settings, exists, exists && v.environment.Active
}

// Version implements instancespec.CatalogView.
func (v *catalogView) Version(engine instancespec.Engine, version string) (instancespec.VersionRef, bool) {
	if v.version == nil || v.version.Engine != engine || v.version.Version != version {
		return instancespec.VersionRef{}, false
	}
	return instancespec.VersionRef{Version: v.version.Version, Image: v.version.Image, Status: v.version.Status}, true
}

// Team implements instancespec.CatalogView.
func (v *catalogView) Team(slug string) (exists, active bool) {
	exists = v.team != nil && v.team.Slug == slug
	return exists, exists && v.team.Active
}

// CostCenter implements instancespec.CatalogView.
func (v *catalogView) CostCenter(code string) (exists, active bool) {
	exists = v.costCenter != nil && v.costCenter.Code == code
	return exists, exists && v.costCenter.Active
}

// ConfigKey implements instancespec.CatalogView.
func (v *catalogView) ConfigKey(_ instancespec.Engine, key string) (instancespec.ConfigKey, bool) {
	entry, exists := v.configKeys[key]
	return entry, exists
}

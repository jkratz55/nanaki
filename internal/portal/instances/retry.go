package instances

import (
	"context"
	"errors"
	"maps"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// newInstanceFrom returns the request that leads to a spec.
func newInstanceFrom(ctx context.Context, queries *dbgen.Queries, spec instancespec.InstanceSpec) (NewInstance, error) {
	in := NewInstance{
		Engine: spec.Engine, Name: spec.Name, Version: spec.Version, MemoryMb: spec.MemoryMb, Replicas: spec.Replicas, TLS: spec.TLS,
		Config: spec.Config,
	}
	environment, err := idOf(queries.FindEnvironment(ctx, spec.Environment))
	if err != nil {
		return in, err
	}
	team, err := idOf(queries.FindTeam(ctx, spec.Team))
	if err != nil {
		return in, err
	}
	costCenter, err := idOf(queries.FindCostCenter(ctx, spec.CostCenter))
	if err != nil {
		return in, err
	}
	in.EnvironmentID, in.TeamID, in.CostCenterID = *environment, *team, *costCenter
	if spec.Dragonfly == nil {
		return in, nil
	}
	in.Dragonfly = &NewDragonfly{Shards: spec.Dragonfly.Shards}
	if snapshot := spec.Dragonfly.Snapshot; snapshot != nil {
		in.Dragonfly.Snapshot = &NewSnapshot{Cron: snapshot.Cron, StorageGb: &snapshot.StorageGb}
	}
	if tiering := spec.Dragonfly.Tiering; tiering != nil {
		in.Dragonfly.TieringStorageGb = &tiering.StorageGb
	}
	return in, nil
}

// idOf returns the ID of what a query has found, or one that nothing has.
func idOf[T dbgen.Environment | dbgen.Team | dbgen.CostCenter](row T, err error) (*string, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return new(uuid.Nil.String()), nil
	}
	if err != nil {
		return nil, err
	}
	switch row := any(row).(type) {
	case dbgen.Environment:
		return &row.ID, nil
	case dbgen.Team:
		return &row.ID, nil
	case dbgen.CostCenter:
		return &row.ID, nil
	}
	return nil, errors.New("this row has no ID")
}

// changeBetween returns the request that changes before to after, but for the owner. Of the
// settings, which a request replaces as a whole, it keeps those of config that are the same
// in both.
func changeBetween(before, after instancespec.InstanceSpec, config map[string]string) Change {
	change := Change{
		Version: ifChanged(before.Version, after.Version), MemoryMb: ifChanged(before.MemoryMb, after.MemoryMb),
		Replicas: ifChanged(before.Replicas, after.Replicas), TLS: ifChanged(before.TLS, after.TLS),
	}
	if !maps.Equal(before.Config, after.Config) {
		merged := map[string]string{}
		maps.Copy(merged, config)
		for key := range before.Config {
			if _, kept := after.Config[key]; !kept {
				delete(merged, key)
			}
		}
		for key, value := range after.Config {
			if old, known := before.Config[key]; !known || old != value {
				merged[key] = value
			}
		}
		change.Config = &merged
	}
	if before.Dragonfly != nil && after.Dragonfly != nil {
		change.Dragonfly = &DragonflyChange{Shards: ifChanged(before.Dragonfly.Shards, after.Dragonfly.Shards)}
		if before.Dragonfly.Snapshot != nil && after.Dragonfly.Snapshot != nil {
			change.Dragonfly.SnapshotCron = ifChanged(before.Dragonfly.Snapshot.Cron, after.Dragonfly.Snapshot.Cron)
		}
	}
	return change
}

// ifChanged returns after, or nil if it is the same as before.
func ifChanged[T comparable](before, after T) *T {
	if before == after {
		return nil
	}
	return &after
}

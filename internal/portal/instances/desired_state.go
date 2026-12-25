package instances

import (
	"context"
	"reflect"

	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
)

const teamFromSpec = "spec"

// SetDesired makes spec the desired state of a managed instance, including what lists show
// of it. A team or a cost center that does not exist is left empty: people can write
// anything into the fleet repository. Nothing is stored; see SaveDesired.
func SetDesired(ctx context.Context, tx *db.Tx, row *dbgen.Instance, spec instancespec.InstanceSpec) error {
	row.DesiredSpec, row.Version = &spec, &spec.Version
	row.MemoryMb, row.Replicas, row.Vcpus = new(clamp(int64(spec.MemoryMb))), new(clamp(int64(spec.Replicas))), nil
	if spec.Dragonfly != nil {
		row.Vcpus = new(clamp(int64(instancespec.DragonflyVCPUs(spec.Dragonfly.Shards, spec.Replicas))))
	}
	row.TeamID, row.TeamSource, row.CostCenterID = nil, teamFromSpec, nil
	found, err := tx.FindTeam(ctx, spec.Team)
	team, err := ifFound(found, err)
	if err != nil {
		return err
	}
	if team != nil {
		row.TeamID = &team.ID
	}
	entry, err := tx.FindCostCenter(ctx, spec.CostCenter)
	costCenter, err := ifFound(entry, err)
	if err != nil {
		return err
	}
	if costCenter != nil {
		row.CostCenterID = &costCenter.ID
	}
	return nil
}

// SaveDesired derives the status of a managed instance anew, after its desired state or
// one of its change requests has changed, and then stores and announces what is different
// from before. The caller has locked the row, and saved the change request already.
func SaveDesired(ctx context.Context, tx *db.Tx, before, next dbgen.Instance) error {
	observed, err := DecodeObserved(next.Observed)
	if err != nil {
		return err
	}
	status, _, err := currentStatus(ctx, tx, next, next.ObservedAt != nil, observed)
	if err != nil {
		return err
	}
	next.Status = string(status)
	if reflect.DeepEqual(before, next) {
		return nil
	}
	err = tx.UpdateDesiredInstance(ctx, dbgen.UpdateDesiredInstanceParams{
		ID: next.ID, Status: next.Status, DesiredSpec: next.DesiredSpec, RenderInputs: next.RenderInputs, GitPath: next.GitPath,
		GitCommit: next.GitCommit, GitPresent: next.GitPresent, ManifestDrift: next.ManifestDrift, Version: next.Version,
		MemoryMb: next.MemoryMb, Replicas: next.Replicas, Vcpus: next.Vcpus, TeamID: next.TeamID, TeamSource: next.TeamSource,
		CostCenterID: next.CostCenterID, DeletedAt: next.DeletedAt,
	})
	if err != nil {
		return err
	}
	if err := announce(ctx, tx, before, next); err != nil || next.ForeignObserved == nil || status.IsLive() {
		return err
	}
	return releaseName(ctx, tx, next)
}

// releaseName records what else had the name of an instance that is history now. The Agent will not
// report it again before something about it changes.
func releaseName(ctx context.Context, tx *db.Tx, row dbgen.Instance) error {
	foreign, err := DecodeObserved(row.ForeignObserved)
	if err != nil {
		return err
	}
	if err := tx.SetForeignObserved(ctx, dbgen.SetForeignObservedParams{ID: row.ID}); err != nil {
		return err
	}
	// Whatever is wrong with it was logged when it was reported.
	return NewRecorder(row.ClusterID, zap.NewNop()).Update(ctx, tx, foreign)
}

// currentStatus derives the status of an instance from its row and its change requests. The
// second result is whether one of those is merged and has not arrived yet.
func currentStatus(
	ctx context.Context, tx *db.Tx, row dbgen.Instance, everObserved bool, observed *agentpb.Instance,
) (Status, bool, error) {
	state := State{Deleted: row.DeletedAt != nil, Managed: row.Managed, EverObserved: everObserved, Observed: observed}
	hasMerged := false
	if row.Managed {
		changes, err := tx.SummarizeChanges(ctx, row.ID)
		if err != nil {
			return "", false, err
		}
		state.CreateRequest, state.DeleteMerged, hasMerged = changes.CreateStatus, changes.DeleteMerged, changes.AnyMerged
	}
	return DeriveStatus(state), hasMerged, nil
}

// announce tells the instance's team, and the one that has just lost it.
func announce(ctx context.Context, tx *db.Tx, before, next dbgen.Instance) error {
	teams := []string{value(next.TeamID)}
	if old := value(before.TeamID); old != "" && old != teams[0] {
		teams = append(teams, old)
	}
	for _, team := range teams {
		event := events.Event{Type: events.InstanceUpdated, ID: next.ID, TeamID: team, ClusterID: next.ClusterID}
		if err := events.Publish(ctx, tx, event); err != nil {
			return err
		}
	}
	return nil
}

// AnnounceChange tells the instance's team about a change request.
func AnnounceChange(ctx context.Context, tx *db.Tx, instance dbgen.Instance, changeID string) error {
	return events.Publish(ctx, tx, events.Event{
		Type: events.ChangeRequestUpdated, ID: changeID, TeamID: value(instance.TeamID), ClusterID: instance.ClusterID,
	})
}

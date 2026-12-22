package instances

import (
	"context"

	"github.com/oapi-codegen/nullable"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

const teamFromAdmin = "admin"

// Assignment says to whom an unmanaged instance belongs. What is not specified stays as it
// is, and null means nobody.
type Assignment struct {
	TeamID       nullable.Nullable[string]
	CostCenterID nullable.Nullable[string]
}

// Assign sets the owner of an unmanaged instance. Without a team set by an administrator,
// the label of the instance decides again.
func Assign(ctx context.Context, tx *db.Tx, by audit.Source, id string, in Assignment) error {
	row, err := tx.LockInstance(ctx, id)
	if row, err = edit.Found(row, err, "instance"); err != nil {
		return err
	}
	if row.Managed {
		return problem.InvalidState("The owner of a managed instance is part of its settings. Change them instead.")
	}
	if !Status(row.Status).IsLive() {
		return problem.InvalidState("The instance is " + row.Status + ".")
	}
	e, next := edit.Update(), row
	edit.SetOptional(e, "teamId", &next.TeamID, in.TeamID)
	edit.SetOptional(e, "costCenterId", &next.CostCenterID, in.CostCenterID)
	if err := checkAssignment(ctx, tx, e, row, next); err != nil {
		return err
	}
	if in.TeamID.IsSpecified() {
		if err := decideTeam(ctx, tx, &next); err != nil {
			return err
		}
	}
	if !e.HasChanges() && next.TeamSource == row.TeamSource {
		return nil
	}
	err = tx.AssignInstance(ctx, dbgen.AssignInstanceParams{
		ID: id, TeamID: next.TeamID, TeamSource: next.TeamSource, CostCenterID: next.CostCenterID,
	})
	if err != nil {
		return err
	}
	entry := by.Entry("instance.assign_team", audit.Target{Type: "instance", ID: id, Name: row.Name}, e.Details()...)
	entry.InstanceID, entry.TeamID, entry.ClusterID = id, value(next.TeamID), row.ClusterID
	if err := audit.Record(ctx, tx, entry); err != nil {
		return err
	}
	return announce(ctx, tx, row, next)
}

// checkAssignment refuses a new owner that is not active.
func checkAssignment(ctx context.Context, tx *db.Tx, e *edit.Edit, before, next dbgen.Instance) error {
	if next.TeamID != nil && value(before.TeamID) != *next.TeamID {
		if err := tx.LockTeamForUse(ctx, *next.TeamID); err != nil {
			return err
		}
		found, err := tx.GetTeam(ctx, *next.TeamID)
		team, err := ifFound(found, err)
		if err != nil {
			return err
		}
		e.Require(team != nil && team.Active, "teamId", instancespec.CodeUnknownTeam, "must be an active team")
	}
	if next.CostCenterID != nil && value(before.CostCenterID) != *next.CostCenterID {
		found, err := tx.GetCostCenter(ctx, *next.CostCenterID)
		costCenter, err := ifFound(found, err)
		if err != nil {
			return err
		}
		e.Require(costCenter != nil && costCenter.Active, "costCenterId", instancespec.CodeUnknownCostCenter,
			"must be an active cost center")
	}
	return e.Err()
}

// decideTeam records that an administrator has decided about the team, or leaves it to the
// label again.
func decideTeam(ctx context.Context, tx *db.Tx, next *dbgen.Instance) error {
	if next.TeamID != nil {
		next.TeamSource = teamFromAdmin
		return nil
	}
	next.TeamSource = teamFromNowhere
	observed, err := DecodeObserved(next.Observed)
	if err != nil {
		return err
	}
	return assignTeam(ctx, tx, next, observed.GetLabels()[naming.LabelTeam])
}

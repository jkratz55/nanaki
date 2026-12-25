package teams

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/oapi-codegen/nullable"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

const maxNameLength = 100

// TeamInput is what a request says about a team. What is not specified stays as it is.
type TeamInput struct {
	Slug                *string // cannot change: it is a label of the team's pods
	Name                *string
	DefaultCostCenterID nullable.Nullable[string]
	Active              *bool
	// IsRestored is whether this is from a backup. The cost center may have been retired since the
	// team got it.
	IsRestored bool
}

func (in TeamInput) apply(ctx context.Context, tx *db.Tx, e *edit.Edit, row *dbgen.Team) error {
	edit.SetOnce(e, "slug", &row.Slug, in.Slug)
	edit.Set(e, "name", &row.Name, in.Name)
	edit.Set(e, "active", &row.Active, in.Active)
	before := row.DefaultCostCenterID
	edit.SetOptional(e, "defaultCostCenterId", &row.DefaultCostCenterID, in.DefaultCostCenterID)

	if err := naming.ValidateSlug(row.Slug); err != nil {
		e.Require(false, "slug", problem.FieldInvalid, "%s", err)
	}
	e.RequireLine("name", row.Name, maxNameLength)
	// One that the team already has may have been retired since.
	if id := row.DefaultCostCenterID; id != nil && (before == nil || *before != *id) {
		costCenter, err := tx.GetCostCenter(ctx, *id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		e.Require(err == nil && (costCenter.Active || in.IsRestored), "defaultCostCenterId", instancespec.CodeUnknownCostCenter,
			"must be an active cost center")
	}
	return e.Err()
}

// CreateTeam adds a team without members.
func CreateTeam(ctx context.Context, tx *db.Tx, by audit.Source, in TeamInput) (dbgen.Team, error) {
	e, row := edit.Create(), dbgen.Team{ID: naming.NewID(), Active: true}
	if err := in.apply(ctx, tx, e, &row); err != nil {
		return row, err
	}
	created, err := tx.InsertTeam(ctx, dbgen.InsertTeamParams{
		ID: row.ID, Slug: row.Slug, Name: row.Name, DefaultCostCenterID: row.DefaultCostCenterID, Active: row.Active,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, problem.NameTaken("team", row.Slug)
	}
	if err != nil {
		return row, err
	}
	return created, recordTeam(ctx, tx, by, "team.create", created, e.Details()...)
}

// UpdateTeam changes a team. One with live instances cannot be deactivated.
func UpdateTeam(ctx context.Context, tx *db.Tx, by audit.Source, id string, in TeamInput) (dbgen.Team, error) {
	row, err := lockTeam(ctx, tx, id)
	if err != nil {
		return row, err
	}
	wasActive := row.Active
	e := edit.Update()
	if err := in.apply(ctx, tx, e, &row); err != nil || !e.HasChanges() {
		return row, err
	}
	if wasActive && !row.Active {
		hasInstances, err := tx.HasTeamInstances(ctx, id)
		if err != nil {
			return row, err
		}
		if hasInstances {
			return row, problem.InvalidState("The team still has instances.")
		}
	}
	row, err = tx.UpdateTeam(ctx, dbgen.UpdateTeamParams{
		ID: id, Name: row.Name, DefaultCostCenterID: row.DefaultCostCenterID, Active: row.Active,
	})
	if err != nil {
		return row, err
	}
	return row, recordTeam(ctx, tx, by, "team.update", row, e.Details()...)
}

func lockTeam(ctx context.Context, tx *db.Tx, id string) (dbgen.Team, error) {
	row, err := tx.LockTeam(ctx, id)
	return edit.Found(row, err, "team")
}

func recordTeam(
	ctx context.Context, tx *db.Tx, by audit.Source, action string, row dbgen.Team, details ...audit.Detail,
) error {
	entry := by.Entry(action, audit.Target{Type: "team", ID: row.ID, Name: row.Slug}, details...)
	entry.TeamID = row.ID
	return audit.Record(ctx, tx, entry)
}

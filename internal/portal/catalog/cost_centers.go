package catalog

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// Limits of SPEC §14.1.
const (
	maxNameLength        = 100
	maxDescriptionLength = 500
	maxNotesLength       = 2000
)

// CostCenterInput is what a request says about a cost center. What is nil stays as it
// is.
type CostCenterInput struct {
	Code   *string // cannot change
	Name   *string
	Active *bool
}

func (in CostCenterInput) apply(e *edit.Edit, row *dbgen.CostCenter) error {
	edit.SetOnce(e, "code", &row.Code, in.Code)
	edit.Set(e, "name", &row.Name, in.Name)
	edit.Set(e, "active", &row.Active, in.Active)

	if err := naming.ValidateCostCenterCode(row.Code); err != nil {
		e.Require(false, "code", problem.FieldInvalid, "%s", err)
	}
	e.RequireLine("name", row.Name, maxNameLength)
	return e.Err()
}

// CreateCostCenter adds a cost center.
func CreateCostCenter(ctx context.Context, tx *db.Tx, by audit.Source, in CostCenterInput) (dbgen.CostCenter, error) {
	e, row := edit.Create(), dbgen.CostCenter{ID: naming.NewID(), Active: true}
	if err := in.apply(e, &row); err != nil {
		return row, err
	}
	created, err := tx.InsertCostCenter(ctx, dbgen.InsertCostCenterParams{
		ID: row.ID, Code: row.Code, Name: row.Name, Active: row.Active,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, problem.NameTaken("cost center", row.Code)
	}
	if err != nil {
		return row, err
	}
	return created, audit.Record(ctx, tx, by.Entry("cost_center.create", costCenterTarget(created), e.Details()...))
}

// UpdateCostCenter changes a cost center.
func UpdateCostCenter(
	ctx context.Context, tx *db.Tx, by audit.Source, id string, in CostCenterInput,
) (dbgen.CostCenter, error) {
	row, err := tx.LockCostCenter(ctx, id)
	if row, err = edit.Found(row, err, "cost center"); err != nil {
		return row, err
	}
	e := edit.Update()
	if err := in.apply(e, &row); err != nil || !e.HasChanges() {
		return row, err
	}
	row, err = tx.UpdateCostCenter(ctx, dbgen.UpdateCostCenterParams{ID: id, Name: row.Name, Active: row.Active})
	if err != nil {
		return row, err
	}
	return row, audit.Record(ctx, tx, by.Entry("cost_center.update", costCenterTarget(row), e.Details()...))
}

func costCenterTarget(row dbgen.CostCenter) audit.Target {
	return audit.Target{Type: "cost_center", ID: row.ID, Name: row.Code}
}

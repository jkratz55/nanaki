package catalog

import (
	"context"
	"errors"
	"regexp"
	"slices"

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

const (
	maxEnumValues    = 100
	maxPatternLength = 500
)

// ConfigKeyInput is what a request says about an entry of the configuration allow-list
// (SPEC §6.8). What is not specified stays as it is.
type ConfigKeyInput struct {
	Engine      *instancespec.Engine    // cannot change
	Key         *string                 // cannot change
	ValueType   *instancespec.ValueType // cannot change
	EnumValues  *[]string
	Min, Max    nullable.Nullable[int64]
	Pattern     nullable.Nullable[string]
	Description *string
	Status      *instancespec.Status
}

func (in ConfigKeyInput) apply(e *edit.Edit, row *dbgen.ConfigKey) error {
	edit.SetOnce(e, "engine", &row.Engine, in.Engine)
	edit.SetOnce(e, "key", &row.Key, in.Key)
	edit.SetOnce(e, "valueType", &row.ValueType, in.ValueType)
	edit.SetList(e, "enumValues", &row.EnumValues, in.EnumValues)
	edit.SetOptional(e, "min", &row.MinValue, in.Min)
	edit.SetOptional(e, "max", &row.MaxValue, in.Max)
	edit.SetOptional(e, "pattern", &row.Pattern, in.Pattern)
	edit.Set(e, "description", &row.Description, in.Description)
	edit.Set(e, "status", &row.Status, in.Status)

	requireEngine(e, row.Engine)
	if row.Engine.IsValid() {
		if err := instancespec.CheckConfigKey(row.Engine, row.Key); err != nil {
			e.Require(false, "key", instancespec.CodeConfigKeyNotAllowed, "%s", err)
		}
	}
	checkConstraints(e, *row)
	e.LimitText("description", row.Description, maxDescriptionLength)
	e.Require(row.Status == instancespec.StatusActive || row.Status == instancespec.StatusDisabled,
		"status", problem.FieldInvalid, "must be active or disabled")
	return e.Err()
}

// checkConstraints accepts only the constraints that the type of the value has. Others
// would have no effect, which the administrator should know.
func checkConstraints(e *edit.Edit, row dbgen.ConfigKey) {
	types := []instancespec.ValueType{
		instancespec.ValueTypeString, instancespec.ValueTypeInt, instancespec.ValueTypeBool, instancespec.ValueTypeEnum,
	}
	if !slices.Contains(types, row.ValueType) {
		e.Require(false, "valueType", problem.FieldInvalid, "must be string, int, bool or enum")
		return
	}
	e.Require(row.ValueType != instancespec.ValueTypeBool || row.Engine != instancespec.EngineRedis,
		"valueType", problem.FieldInvalid, "must be enum with the values yes and no: Redis does not know true and false")
	if row.ValueType == instancespec.ValueTypeEnum {
		checkEnumValues(e, row.EnumValues)
	} else {
		e.Require(len(row.EnumValues) == 0, "enumValues", problem.FieldInvalid, "is only for the type enum")
	}
	isInt := row.ValueType == instancespec.ValueTypeInt
	e.Require(isInt || row.MinValue == nil, "min", problem.FieldInvalid, "is only for the type int")
	e.Require(isInt || row.MaxValue == nil, "max", problem.FieldInvalid, "is only for the type int")
	e.Require(row.MinValue == nil || row.MaxValue == nil || *row.MinValue <= *row.MaxValue,
		"max", problem.FieldInvalid, "must not be less than min")
	if row.Pattern != nil {
		e.Require(row.ValueType == instancespec.ValueTypeString, "pattern", problem.FieldInvalid, "is only for the type string")
		e.LimitText("pattern", *row.Pattern, maxPatternLength)
		_, err := regexp.Compile(*row.Pattern)
		e.Require(err == nil, "pattern", problem.FieldInvalid, "is not a regular expression: %v", err)
	}
}

func checkEnumValues(e *edit.Edit, values []string) {
	e.Require(len(values) > 0, "enumValues", problem.FieldRequired, "must not be empty")
	e.Require(len(values) <= maxEnumValues, "enumValues", problem.FieldTooLong, "must have at most %d entries", maxEnumValues)
	seen := map[string]bool{}
	for _, value := range values {
		e.Require(!seen[value], "enumValues", problem.FieldDuplicate, "contains %q twice", value)
		seen[value] = true
		if err := instancespec.CheckConfigText(value); err != nil {
			e.Require(false, "enumValues", problem.FieldInvalid, "contains %q, which %s", value, err)
		}
	}
}

// CreateConfigKey allows users to change a setting.
func CreateConfigKey(ctx context.Context, tx *db.Tx, by audit.Source, in ConfigKeyInput) (dbgen.ConfigKey, error) {
	e := edit.Create()
	row := dbgen.ConfigKey{ID: naming.NewID(), EnumValues: []string{}, Status: instancespec.StatusActive}
	if err := in.apply(e, &row); err != nil {
		return row, err
	}
	created, err := tx.InsertConfigKey(ctx, dbgen.InsertConfigKeyParams{
		ID: row.ID, Engine: row.Engine, Key: row.Key, ValueType: row.ValueType, EnumValues: row.EnumValues,
		MinValue: row.MinValue, MaxValue: row.MaxValue, Pattern: row.Pattern, Description: row.Description, Status: row.Status,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, problem.NameTaken(string(row.Engine)+" setting", row.Key)
	}
	if err != nil {
		return row, err
	}
	return created, audit.Record(ctx, tx, by.Entry("config_key.create", configKeyTarget(created), e.Details()...))
}

// UpdateConfigKey changes an entry of the allow-list. Values that instances already
// have stay valid (rule V8 of SPEC §6.5).
func UpdateConfigKey(
	ctx context.Context, tx *db.Tx, by audit.Source, id string, in ConfigKeyInput,
) (dbgen.ConfigKey, error) {
	row, err := tx.LockConfigKey(ctx, id)
	if row, err = edit.Found(row, err, "setting"); err != nil {
		return row, err
	}
	e := edit.Update()
	if err := in.apply(e, &row); err != nil || !e.HasChanges() {
		return row, err
	}
	row, err = tx.UpdateConfigKey(ctx, dbgen.UpdateConfigKeyParams{
		ID: id, EnumValues: row.EnumValues, MinValue: row.MinValue, MaxValue: row.MaxValue, Pattern: row.Pattern,
		Description: row.Description, Status: row.Status,
	})
	if err != nil {
		return row, err
	}
	return row, audit.Record(ctx, tx, by.Entry("config_key.update", configKeyTarget(row), e.Details()...))
}

func configKeyTarget(row dbgen.ConfigKey) audit.Target {
	return audit.Target{Type: "config_key", ID: row.ID, Name: string(row.Engine) + " " + row.Key}
}

package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

const maxSettingsBytes = 16 * 1024

// EnvironmentInput is what a request says about an environment. What is nil stays as
// it is.
type EnvironmentInput struct {
	Name        *string // cannot change
	ClusterID   *string // cannot change; a cluster has at most one environment
	DisplayName *string
	Active      *bool
	SortOrder   *int
	// Settings is the document of SPEC §6.12. It replaces the old one entirely, and what
	// it leaves out gets its default.
	Settings json.RawMessage
	// ETag is that of the environment which the request is based on (EnvironmentETag). If it
	// is nil, the request applies to whatever there is.
	ETag *string
	// IsRestored accepts a new environment whose Key Vault settings overlap with those of another
	// one. The caller has to warn about it.
	IsRestored bool
}

func (in EnvironmentInput) apply(e *edit.Edit, row *dbgen.Environment) error {
	edit.SetOnce(e, "name", &row.Name, in.Name)
	edit.SetOnce(e, "clusterId", &row.ClusterID, in.ClusterID)
	edit.Set(e, "displayName", &row.DisplayName, in.DisplayName)
	edit.Set(e, "active", &row.Active, in.Active)
	if in.SortOrder != nil {
		inRange := *in.SortOrder >= math.MinInt32 && *in.SortOrder <= math.MaxInt32
		e.Require(inRange, "sortOrder", problem.FieldInvalid, "is too large")
		if inRange {
			edit.Set(e, "sortOrder", &row.SortOrder, new(int32(*in.SortOrder))) //nolint:gosec // Checked above.
		}
	}
	if err := in.applySettings(e, row); err != nil {
		return err
	}

	requireSlug(e, "name", row.Name)
	e.Require(row.ClusterID != "", "clusterId", problem.FieldRequired, "must not be empty")
	e.RequireLine("displayName", row.DisplayName, maxNameLength)
	return e.Err()
}

func (in EnvironmentInput) applySettings(e *edit.Edit, row *dbgen.Environment) error {
	if in.Settings == nil {
		e.Require(!e.IsNew(), "settings", problem.FieldRequired, "must not be empty")
		return nil
	}
	if len(in.Settings) > maxSettingsBytes {
		e.Require(false, "settings", problem.FieldTooLong, "must be at most %d KiB", maxSettingsBytes/1024)
		return nil
	}
	if bytes.Contains(in.Settings, []byte(`\u0000`)) { // PostgreSQL has no such character.
		e.Require(false, "settings", instancespec.CodeInvalidSetting, "must not contain the character NUL")
		return nil
	}
	settings, err := instancespec.ParseEnvironmentSettings(in.Settings)
	if err != nil {
		e.Require(false, "settings", instancespec.CodeInvalidSetting, "%s", err)
		return nil
	}
	for _, found := range instancespec.ValidateSettings(settings) {
		found.Field = "settings." + found.Field
		e.Reject(found)
	}
	before := row.Settings
	if e.IsNew() {
		before = instancespec.DefaultEnvironmentSettings()
	}
	differences, err := compareSettings(before, settings)
	if err != nil {
		return err
	}
	e.Note(differences...)
	row.Settings = settings
	return nil
}

// CreateEnvironment makes a cluster available for provisioning.
func CreateEnvironment(ctx context.Context, tx *db.Tx, by audit.Source, in EnvironmentInput) (dbgen.Environment, error) {
	e, row := edit.Create(), dbgen.Environment{ID: naming.NewID(), Active: true}
	if err := in.apply(e, &row); err != nil {
		return row, err
	}
	if _, err := tx.LockCluster(ctx, row.ClusterID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = problem.Invalid(instancespec.FieldError{
				Field: "clusterId", Code: problem.FieldUnknownCluster, Message: "This cluster does not exist.",
			})
		}
		return row, err
	}
	if !in.IsRestored {
		if err := checkKeyVault(ctx, tx, row.ID, nil, row.Settings.KeyVault); err != nil {
			return row, err
		}
	}
	created, err := tx.InsertEnvironment(ctx, dbgen.InsertEnvironmentParams{
		ID: row.ID, Name: row.Name, DisplayName: row.DisplayName, ClusterID: row.ClusterID, Settings: row.Settings,
		Active: row.Active, SortOrder: row.SortOrder,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, environmentConflict(ctx, tx, row)
	}
	if err != nil {
		return row, err
	}
	err = tx.AdoptInstancesOfCluster(ctx, dbgen.AdoptInstancesOfClusterParams{ClusterID: row.ClusterID, EnvironmentID: row.ID})
	if err != nil {
		return row, err
	}
	return created, recordEnvironment(ctx, tx, by, "environment.create", created, e)
}

// environmentConflict finds out why an environment could not be inserted.
func environmentConflict(ctx context.Context, tx *db.Tx, row dbgen.Environment) error {
	_, err := tx.FindEnvironment(ctx, row.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem.InvalidState("The cluster has an environment already.")
	}
	if err != nil {
		return err
	}
	return problem.NameTaken("environment", row.Name)
}

// UpdateEnvironment changes an environment. New settings take effect the next time an
// instance is created or changed (SPEC §6.12).
func UpdateEnvironment(
	ctx context.Context, tx *db.Tx, by audit.Source, id string, in EnvironmentInput,
) (dbgen.Environment, error) {
	row, err := tx.LockEnvironment(ctx, id)
	if row, err = edit.Found(row, err, "environment"); err != nil {
		return row, err
	}
	if err := checkEnvironmentETag(in.ETag, row); err != nil {
		return row, err
	}
	before := row.Settings
	e := edit.Update()
	if err := in.apply(e, &row); err != nil || !e.HasChanges() {
		return row, err
	}
	if err := checkNamespaces(ctx, tx, id, before, row.Settings); err != nil {
		return row, err
	}
	if err := checkKeyVault(ctx, tx, id, before.KeyVault, row.Settings.KeyVault); err != nil {
		return row, err
	}
	row, err = tx.UpdateEnvironment(ctx, dbgen.UpdateEnvironmentParams{
		ID: id, DisplayName: row.DisplayName, Settings: row.Settings, Active: row.Active, SortOrder: row.SortOrder,
	})
	if err != nil {
		return row, err
	}
	return row, recordEnvironment(ctx, tx, by, "environment.update", row, e)
}

// EnvironmentETag identifies a version of an environment, for requests that are based on it.
func EnvironmentETag(row dbgen.Environment) string {
	return strconv.Quote(strconv.FormatInt(row.Version, 10))
}

// checkEnvironmentETag compares what a request is based on with the environment as it is.
func checkEnvironmentETag(etag *string, row dbgen.Environment) error {
	switch {
	case etag == nil || *etag == EnvironmentETag(row):
		return nil
	case *etag == "":
		return problem.New(problem.CodePreconditionRequired, "Send the header If-Match with the etag of the environment.")
	default:
		return problem.New(problem.CodePreconditionFailed, "The environment has changed in the meantime. Reload it and try again.")
	}
}

// checkKeyVault refuses a vault and prefix with which instances of two environments could
// have the same secret. Names are only unique within an environment.
func checkKeyVault(ctx context.Context, tx *db.Tx, id string, before, after *instancespec.KeyVaultSettings) error {
	if after == nil || before != nil && *before == *after {
		return nil
	}
	if err := tx.LockKeyVaults(ctx); err != nil {
		return err
	}
	rows, err := tx.ListEnvironments(ctx, nil)
	if err != nil {
		return err
	}
	for _, row := range rows {
		other := row.Environment
		if other.ID == id || other.Settings.KeyVault == nil || !after.Overlaps(*other.Settings.KeyVault) {
			continue
		}
		return problem.Invalid(instancespec.FieldError{
			Field: "settings.keyVault.secretNamePrefix", Code: instancespec.CodeInvalidSetting,
			Message: fmt.Sprintf("must not be like that of the environment %s (%s), which uses the same vault: "+
				"instances of the same name would overwrite each other's password", other.Name, other.Settings.KeyVault.SecretNamePrefix),
		})
	}
	return nil
}

// checkNamespaces refuses to change the namespace of an engine that has instances. They
// would stay behind in the old one while the Portal renders them into the new one. To go back
// to where they are is fine.
func checkNamespaces(ctx context.Context, tx *db.Tx, id string, before, after instancespec.EnvironmentSettings) error {
	for _, engine := range []instancespec.Engine{instancespec.EngineRedis, instancespec.EngineDragonfly} {
		namespace := after.ForEngine(engine).Namespace
		if before.ForEngine(engine).Namespace == namespace {
			continue
		}
		hasInstances, err := tx.HasManagedInstances(ctx, dbgen.HasManagedInstancesParams{
			EnvironmentID: &id, Engine: engine, ExceptNamespace: namespace,
		})
		if err != nil {
			return err
		}
		if hasInstances {
			return problem.InvalidState(
				"The namespace for " + string(engine) + " cannot change while the environment has such instances in another one.")
		}
	}
	return nil
}

func recordEnvironment(
	ctx context.Context, tx *db.Tx, by audit.Source, action string, row dbgen.Environment, e *edit.Edit,
) error {
	entry := by.Entry(action, audit.Target{Type: "environment", ID: row.ID, Name: row.Name}, e.Details()...)
	entry.ClusterID = row.ClusterID
	return audit.Record(ctx, tx, entry)
}

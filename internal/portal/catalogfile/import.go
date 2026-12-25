package catalogfile

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/oapi-codegen/nullable"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
	"github.com/jkratz55/nanaki/internal/portal/teams"
)

// Import adds and changes what file contains, all of it or nothing. It never deletes
// anything. A *problem.Error lists everything that is wrong with the file.
//
// The file may be a backup that an older release has written, and the only one there is. What
// that release allowed must not keep the rest from being restored: it is converted, or accepted
// with a warning.
func Import(ctx context.Context, store *db.Store, by audit.Source, file File) (warnings []string, err error) {
	return db.InTx(ctx, store, func(tx *db.Tx) ([]string, error) {
		i := &importer{tx: tx, by: by, file: file}
		// Later entries refer to earlier ones.
		for _, step := range []func(context.Context) error{
			i.importCostCenters, i.importTeams, i.importVersions, i.importConfigKeys, i.importClusters, i.importEnvironments,
			i.importAdmins,
		} {
			if err := step(ctx); err != nil {
				return nil, err
			}
		}
		if len(i.problems) > 0 {
			return nil, problem.Invalid(i.problems...)
		}
		shared, err := sharedKeyVaults(ctx, tx)
		return append(i.warnings, shared...), err
	})
}

// sharedKeyVaults returns a warning for every two environments that could write to the same
// secrets. New ones are refused, but older releases have accepted them.
func sharedKeyVaults(ctx context.Context, tx *db.Tx) (warnings []string, err error) {
	rows, err := tx.ListEnvironments(ctx, nil)
	if err != nil {
		return nil, err
	}
	for n, row := range rows {
		mine := row.Environment.Settings.KeyVault
		for _, other := range rows[n+1:] {
			theirs := other.Environment.Settings.KeyVault
			if mine != nil && theirs != nil && mine.Overlaps(*theirs) {
				warnings = append(warnings, fmt.Sprintf("the environments %s and %s use the same Key Vault with similar prefixes (%q and %q): "+
					"the password of an instance is not published if the other one has an instance of the same name. Change one of the prefixes.",
					row.Environment.Name, other.Environment.Name, mine.SecretNamePrefix, theirs.SecretNamePrefix))
			}
		}
	}
	return warnings, nil
}

// importer applies a file. It carries on after an entry with a problem, in order to
// find them all; the transaction is rolled back in the end.
type importer struct {
	tx       *db.Tx
	by       audit.Source
	file     File
	problems []instancespec.FieldError
	warnings []string
}

// namesInFile are the fields that the file calls something else than the API.
var namesInFile = map[string]string{
	"isDefault": "default", "clusterId": "cluster", "defaultCostCenterId": "defaultCostCenter",
}

// errSkip means that an entry refers to another one of the file that has a problem.
var errSkip = errors.New("refers to an entry that has a problem")

// forEach applies the entries of a list. The key of each entry must be unique.
func forEach[T any](i *importer, list string, entries []T, key func(T) string, apply func(T) error) error {
	seen := map[string]bool{}
	for n, entry := range entries {
		path := fmt.Sprintf("%s[%d]", list, n)
		if seen[key(entry)] {
			i.reject(path, problem.FieldDuplicate, fmt.Sprintf("%q is in the list twice", key(entry)))
			continue
		}
		seen[key(entry)] = true
		if err := i.note(path, apply(entry)); err != nil {
			return err
		}
	}
	return nil
}

func (i *importer) reject(path string, code instancespec.Code, message string) {
	i.problems = append(i.problems, instancespec.FieldError{Field: path, Code: code, Message: message})
}

// note keeps a problem with the entry at path and returns any other error.
func (i *importer) note(path string, err error) error {
	var found *problem.Error
	switch {
	case errors.Is(err, errSkip):
		return nil
	case !errors.As(err, &found):
		return err
	case len(found.Fields) == 0:
		i.reject(path, instancespec.Code(found.Code), found.Message)
	}
	for _, field := range found.Fields {
		if name, differs := namesInFile[field.Field]; differs {
			field.Field = name
		}
		field.Field = path + "." + field.Field
		i.problems = append(i.problems, field)
	}
	return nil
}

// put updates the row that find returns, or creates one if there is none.
func put[Row any](row Row, err error, update func(Row) error, create func() error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return create()
	}
	if err != nil {
		return err
	}
	return update(row)
}

func (i *importer) importCostCenters(ctx context.Context) error {
	return forEach(i, "costCenters", i.file.CostCenters, func(c CostCenter) string { return c.Code }, func(c CostCenter) error {
		in := catalog.CostCenterInput{Code: &c.Code, Name: c.Name, Active: c.Active}
		row, err := i.tx.FindCostCenter(ctx, c.Code)
		return put(row, err, func(row dbgen.CostCenter) error {
			_, err := catalog.UpdateCostCenter(ctx, i.tx, i.by, row.ID, in)
			return err
		}, func() error {
			_, err := catalog.CreateCostCenter(ctx, i.tx, i.by, in)
			return err
		})
	})
}

func (i *importer) importTeams(ctx context.Context) error {
	return forEach(i, "teams", i.file.Teams, func(t Team) string { return t.Slug }, func(t Team) error {
		in := teams.TeamInput{Slug: &t.Slug, Name: t.Name, Active: t.Active, IsRestored: true}
		if err := i.resolveCostCenter(ctx, t.DefaultCostCenter, &in); err != nil {
			return err
		}
		row, err := i.tx.FindTeam(ctx, t.Slug)
		err = put(row, err, func(row dbgen.Team) error {
			_, err := teams.UpdateTeam(ctx, i.tx, i.by, row.ID, in)
			return err
		}, func() error {
			row, err = teams.CreateTeam(ctx, i.tx, i.by, in)
			return err
		})
		if err != nil {
			return err
		}
		return i.importMembers(ctx, row, t)
	})
}

// resolveCostCenter finds the cost center that a team refers to.
func (i *importer) resolveCostCenter(ctx context.Context, code nullable.Nullable[string], in *teams.TeamInput) error {
	if !code.IsSpecified() || code.IsNull() {
		in.DefaultCostCenterID = code
		return nil
	}
	wanted := code.MustGet()
	row, err := i.tx.FindCostCenter(ctx, wanted)
	if errors.Is(err, pgx.ErrNoRows) {
		if slices.ContainsFunc(i.file.CostCenters, func(c CostCenter) bool { return c.Code == wanted }) {
			return errSkip
		}
		return problem.Invalid(instancespec.FieldError{
			Field: "defaultCostCenter", Code: instancespec.CodeUnknownCostCenter, Message: fmt.Sprintf("there is no cost center %q", wanted),
		})
	}
	in.DefaultCostCenterID = nullable.NewNullableWithValue(row.ID)
	return err
}

func (i *importer) importMembers(ctx context.Context, team dbgen.Team, entry Team) error {
	list := "members"
	inner := &importer{}
	err := forEach(inner, list, entry.Members, func(m Member) string { return strings.ToLower(m.Email) }, func(m Member) error {
		_, err := teams.AddMember(ctx, i.tx, i.by, teams.AsAdmin, team.ID, m.Email, m.Role)
		return err
	})
	if err != nil || len(inner.problems) == 0 {
		return err
	}
	return problem.Invalid(inner.problems...)
}

func (i *importer) importVersions(ctx context.Context) error {
	key := func(v Version) string { return string(v.Engine) + " " + v.Version }
	return forEach(i, "versions", i.file.Versions, key, func(v Version) error {
		in := catalog.VersionInput{
			Engine: &v.Engine, Version: &v.Version, Image: v.Image, Status: v.Status, IsDefault: v.Default, Notes: v.Notes,
			LicenseNote: v.LicenseNote, CountsTowardVCPULimit: v.CountsTowardVCPULimit,
		}
		row, err := i.tx.FindVersion(ctx, dbgen.FindVersionParams{Engine: v.Engine, Version: v.Version})
		return put(row, err, func(row dbgen.Version) error {
			_, err := catalog.UpdateVersion(ctx, i.tx, i.by, row.ID, in)
			return err
		}, func() error {
			_, err := catalog.CreateVersion(ctx, i.tx, i.by, in)
			return err
		})
	})
}

func (i *importer) importConfigKeys(ctx context.Context) error {
	key := func(k ConfigKey) string { return string(k.Engine) + " " + k.Key }
	return forEach(i, "configKeys", i.file.ConfigKeys, key, func(k ConfigKey) error {
		if k.Engine == instancespec.EngineRedis && k.ValueType != nil && *k.ValueType == instancespec.ValueTypeBool {
			// Like the migration 0009 does with what is in the database.
			k.ValueType, k.EnumValues = new(instancespec.ValueTypeEnum), &[]string{"yes", "no"}
			i.warnings = append(i.warnings, fmt.Sprintf("the Redis setting %s has the values yes and no instead of the type bool now", k.Key))
		}
		in := catalog.ConfigKeyInput{
			Engine: &k.Engine, Key: &k.Key, ValueType: k.ValueType, EnumValues: k.EnumValues, Min: k.Min, Max: k.Max,
			Pattern: k.Pattern, Description: k.Description, Status: k.Status,
		}
		row, err := i.tx.FindConfigKey(ctx, dbgen.FindConfigKeyParams{Engine: k.Engine, Key: k.Key})
		return put(row, err, func(row dbgen.ConfigKey) error {
			_, err := catalog.UpdateConfigKey(ctx, i.tx, i.by, row.ID, in)
			return err
		}, func() error {
			_, err := catalog.CreateConfigKey(ctx, i.tx, i.by, in)
			return err
		})
	})
}

func (i *importer) importClusters(ctx context.Context) error {
	return forEach(i, "clusters", i.file.Clusters, func(c Cluster) string { return c.Name }, func(c Cluster) error {
		in := catalog.ClusterInput{Name: &c.Name, DisplayName: c.DisplayName, Description: c.Description}
		row, err := i.tx.FindCluster(ctx, c.Name)
		return put(row, err, func(row dbgen.Cluster) error {
			_, err := catalog.UpdateCluster(ctx, i.tx, i.by, row.ID, in)
			return err
		}, func() error {
			_, err := catalog.CreateCluster(ctx, i.tx, i.by, in)
			return err
		})
	})
}

func (i *importer) importEnvironments(ctx context.Context) error {
	return forEach(i, "environments", i.file.Environments, func(e Environment) string { return e.Name }, func(e Environment) error {
		in := catalog.EnvironmentInput{
			Name: &e.Name, DisplayName: e.DisplayName, Active: e.Active, SortOrder: e.SortOrder, Settings: e.Settings,
		}
		if e.Cluster != nil {
			id, err := i.findCluster(ctx, *e.Cluster)
			if err != nil {
				return err
			}
			in.ClusterID = &id
		}
		row, err := i.tx.FindEnvironment(ctx, e.Name)
		return put(row, err, func(row dbgen.Environment) error {
			_, err := catalog.UpdateEnvironment(ctx, i.tx, i.by, row.ID, in)
			return err
		}, func() error {
			in.IsRestored = true
			_, err := catalog.CreateEnvironment(ctx, i.tx, i.by, in)
			return err
		})
	})
}

// findCluster returns the ID of the cluster that an environment refers to.
func (i *importer) findCluster(ctx context.Context, name string) (id string, err error) {
	row, err := i.tx.FindCluster(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		if slices.ContainsFunc(i.file.Clusters, func(c Cluster) bool { return c.Name == name }) {
			return "", errSkip
		}
		return "", problem.Invalid(instancespec.FieldError{
			Field: "cluster", Code: problem.FieldUnknownCluster, Message: fmt.Sprintf("there is no cluster %q", name),
		})
	}
	return row.ID, err
}

func (i *importer) importAdmins(ctx context.Context) error {
	return forEach(i, "admins", i.file.Admins, strings.ToLower, func(email string) error {
		_, err := teams.AppointAdmin(ctx, i.tx, i.by, email)
		return err
	})
}

package catalogfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/oapi-codegen/nullable"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// formatVersion is the only layout that exists so far.
const formatVersion = 1

// nobody is the ID of a user that does not exist. Listing teams needs one.
const nobody = "00000000-0000-0000-0000-000000000000"

// File is the content of a catalog file. What an entry leaves out stays as it is in the
// database, or gets its default if the entry is new.
type File struct {
	FormatVersion int           `json:"formatVersion"`
	CostCenters   []CostCenter  `json:"costCenters,omitempty"`
	Teams         []Team        `json:"teams,omitempty"`
	Versions      []Version     `json:"versions,omitempty"`
	ConfigKeys    []ConfigKey   `json:"configKeys,omitempty"`
	Clusters      []Cluster     `json:"clusters,omitempty"`
	Environments  []Environment `json:"environments,omitempty"`
	Admins        []string      `json:"admins,omitempty"` // e-mail addresses
}

// CostCenter is identified by its code.
type CostCenter struct {
	Code   string  `json:"code"`
	Name   *string `json:"name,omitempty"`
	Active *bool   `json:"active,omitempty"`
}

// Team is identified by its slug.
type Team struct {
	Slug              string                    `json:"slug"`
	Name              *string                   `json:"name,omitempty"`
	DefaultCostCenter nullable.Nullable[string] `json:"defaultCostCenter,omitempty"` // its code
	Active            *bool                     `json:"active,omitempty"`
	Members           []Member                  `json:"members,omitempty"`
}

// Member is identified by their e-mail address.
type Member struct {
	Email string        `json:"email"`
	Role  auth.TeamRole `json:"role"`
}

// Version is identified by engine and version.
type Version struct {
	Engine                instancespec.Engine  `json:"engine"`
	Version               string               `json:"version"`
	Image                 *string              `json:"image,omitempty"`
	Status                *instancespec.Status `json:"status,omitempty"`
	Default               *bool                `json:"default,omitempty"`
	Notes                 *string              `json:"notes,omitempty"`
	LicenseNote           *string              `json:"licenseNote,omitempty"`
	CountsTowardVCPULimit *bool                `json:"countsTowardVcpuLimit,omitempty"`
}

// ConfigKey is identified by engine and key.
type ConfigKey struct {
	Engine      instancespec.Engine       `json:"engine"`
	Key         string                    `json:"key"`
	ValueType   *instancespec.ValueType   `json:"valueType,omitempty"`
	EnumValues  *[]string                 `json:"enumValues,omitempty"`
	Min         nullable.Nullable[int64]  `json:"min,omitempty"`
	Max         nullable.Nullable[int64]  `json:"max,omitempty"`
	Pattern     nullable.Nullable[string] `json:"pattern,omitempty"`
	Status      *instancespec.Status      `json:"status,omitempty"`
	Description *string                   `json:"description,omitempty"`
}

// Cluster is identified by its name. Its tokens are not exported.
type Cluster struct {
	Name        string  `json:"name"`
	DisplayName *string `json:"displayName,omitempty"`
	Description *string `json:"description,omitempty"`
}

// Environment is identified by its name.
type Environment struct {
	Name        string          `json:"name"`
	DisplayName *string         `json:"displayName,omitempty"`
	Cluster     *string         `json:"cluster,omitempty"` // its name
	Active      *bool           `json:"active,omitempty"`
	SortOrder   *int            `json:"sortOrder,omitempty"`
	Settings    json.RawMessage `json:"settings,omitempty"` // the document of SPEC §6.12
}

// Parse reads a file. Keys that it does not know are errors, because they are more
// likely to be misspelt than unimportant.
func Parse(content []byte) (File, error) {
	var file File
	if err := yaml.UnmarshalStrict(content, &file); err != nil {
		return File{}, fmt.Errorf("read the catalog file: %w", err)
	}
	if file.FormatVersion != formatVersion {
		return File{}, fmt.Errorf("read the catalog file: formatVersion is %d, but must be %d", file.FormatVersion, formatVersion)
	}
	return file, nil
}

// Encode returns the file as YAML.
func (f File) Encode() ([]byte, error) {
	return yaml.Marshal(f)
}

// WriteTo writes the file to path. An existing file is replaced only once the new one is
// complete.
func (f File) WriteTo(path string) error {
	content, err := f.Encode()
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temporary.Name()) }() // Does nothing after the renaming.
	_, err = temporary.Write(content)
	if err := errors.Join(err, temporary.Sync(), temporary.Close()); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

// isEmpty reports whether the file has nothing that somebody has entered. Versions and
// settings are in every new database.
func (f File) isEmpty() bool {
	return len(f.CostCenters) == 0 && len(f.Teams) == 0 && len(f.Clusters) == 0 && len(f.Environments) == 0
}

func (f *File) readCostCenters(ctx context.Context, queries *dbgen.Queries) error {
	rows, err := queries.ListCostCenters(ctx)
	for _, row := range rows {
		f.CostCenters = append(f.CostCenters, CostCenter{Code: row.Code, Name: &row.Name, Active: &row.Active})
	}
	return err
}

func (f *File) readTeams(ctx context.Context, queries *dbgen.Queries) error {
	rows, err := queries.ListTeams(ctx, dbgen.ListTeamsParams{ViewerID: nobody, Everything: true})
	if err != nil {
		return err
	}
	for _, row := range rows {
		members, err := queries.ListTeamMembers(ctx, row.Team.ID)
		if err != nil {
			return err
		}
		team := Team{
			Slug: row.Team.Slug, Name: &row.Team.Name, DefaultCostCenter: optional(row.CostCenterCode), Active: &row.Team.Active,
		}
		for _, member := range members {
			team.Members = append(team.Members, Member{Email: member.User.Email, Role: auth.TeamRole(member.Role)})
		}
		f.Teams = append(f.Teams, team)
	}
	return nil
}

func (f *File) readVersions(ctx context.Context, queries *dbgen.Queries) error {
	rows, err := queries.ListVersions(ctx)
	catalog.SortVersions(rows)
	for _, row := range rows {
		f.Versions = append(f.Versions, Version{
			Engine: row.Engine, Version: row.Version, Image: &row.Image, Status: &row.Status, Default: &row.IsDefault,
			Notes: &row.Notes, LicenseNote: &row.LicenseNote, CountsTowardVCPULimit: &row.CountsTowardVCPULimit,
		})
	}
	return err
}

func (f *File) readConfigKeys(ctx context.Context, queries *dbgen.Queries) error {
	rows, err := queries.ListConfigKeys(ctx)
	for _, row := range rows {
		key := ConfigKey{
			Engine: row.Engine, Key: row.Key, ValueType: &row.ValueType, Status: &row.Status, Description: &row.Description,
		}
		// Only what the type has. Limits that are absent are written as null, because an
		// import would otherwise leave alone what the other database has.
		switch row.ValueType {
		case instancespec.ValueTypeEnum:
			key.EnumValues = &row.EnumValues
		case instancespec.ValueTypeInt:
			key.Min, key.Max = optional(row.MinValue), optional(row.MaxValue)
		case instancespec.ValueTypeString:
			key.Pattern = optional(row.Pattern)
		case instancespec.ValueTypeBool:
		}
		f.ConfigKeys = append(f.ConfigKeys, key)
	}
	return err
}

func (f *File) readClusters(ctx context.Context, queries *dbgen.Queries) error {
	rows, err := queries.ListClusters(ctx, nil)
	for _, row := range rows {
		cluster := row.Cluster
		f.Clusters = append(f.Clusters, Cluster{
			Name: cluster.Name, DisplayName: &cluster.DisplayName, Description: &cluster.Description,
		})
	}
	return err
}

func (f *File) readEnvironments(ctx context.Context, queries *dbgen.Queries) error {
	rows, err := queries.ListEnvironments(ctx, nil)
	if err != nil {
		return err
	}
	for _, row := range rows {
		settings, err := json.Marshal(row.Environment.Settings)
		if err != nil {
			return err
		}
		f.Environments = append(f.Environments, Environment{
			Name: row.Environment.Name, DisplayName: &row.Environment.DisplayName, Cluster: &row.ClusterName,
			Active: &row.Environment.Active, SortOrder: new(int(row.Environment.SortOrder)), Settings: settings,
		})
	}
	return nil
}

func (f *File) readAdmins(ctx context.Context, queries *dbgen.Queries) error {
	rows, err := queries.ListAdmins(ctx)
	for _, row := range rows {
		f.Admins = append(f.Admins, row.Email)
	}
	return err
}

// optional writes a missing value as null.
func optional[T any](value *T) nullable.Nullable[T] {
	if value == nil {
		return nullable.NewNullNullable[T]()
	}
	return nullable.NewNullableWithValue(*value)
}

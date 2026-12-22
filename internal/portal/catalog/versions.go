package catalog

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/mod/semver"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

const (
	maxVersionLength = 100
	maxImageLength   = 500
)

// imagePattern is that of the field image of a RedisInstance (SPEC §7.1): a tag and no
// digest.
var imagePattern = regexp.MustCompile(`^[^@\s]+:[^@:/\s]+$`)

// VersionInput is what a request says about an engine version. What is nil stays as it
// is.
type VersionInput struct {
	Engine                *instancespec.Engine // cannot change
	Version               *string              // cannot change
	Image                 *string              // cannot change while an instance has the version
	Status                *instancespec.Status
	IsDefault             *bool
	Notes                 *string
	LicenseNote           *string
	CountsTowardVCPULimit *bool
}

func (in VersionInput) apply(e *edit.Edit, row *dbgen.Version, inUse bool) error {
	edit.SetOnce(e, "engine", &row.Engine, in.Engine)
	edit.SetOnce(e, "version", &row.Version, in.Version)
	if inUse {
		// The next change to one of the instances would silently replace what it runs.
		edit.SetOnce(e, "image", &row.Image, in.Image)
	} else {
		edit.Set(e, "image", &row.Image, in.Image)
	}
	edit.Set(e, "status", &row.Status, in.Status)
	edit.Set(e, "isDefault", &row.IsDefault, in.IsDefault)
	edit.Set(e, "notes", &row.Notes, in.Notes)
	edit.Set(e, "licenseNote", &row.LicenseNote, in.LicenseNote)
	edit.Set(e, "countsTowardVcpuLimit", &row.CountsTowardVCPULimit, in.CountsTowardVCPULimit)

	requireEngine(e, row.Engine)
	e.Require(semver.Canonical("v"+row.Version) == "v"+row.Version, "version", problem.FieldInvalid,
		"must be a semantic version, such as 8.12.2")
	e.LimitText("version", row.Version, maxVersionLength)
	e.Require(imagePattern.MatchString(row.Image), "image", problem.FieldInvalid, "must have the form repository:tag")
	e.LimitText("image", row.Image, maxImageLength)
	statuses := []instancespec.Status{instancespec.StatusActive, instancespec.StatusDeprecated, instancespec.StatusDisabled}
	e.Require(slices.Contains(statuses, row.Status), "status", problem.FieldInvalid, "must be active, deprecated or disabled")
	e.Require(!row.IsDefault || row.Status == instancespec.StatusActive, "isDefault", problem.FieldInvalid,
		"must be false unless the version is active: make another version the default first")
	e.LimitText("notes", row.Notes, maxNotesLength)
	e.LimitText("licenseNote", row.LicenseNote, maxNotesLength)
	return e.Err()
}

func requireEngine(e *edit.Edit, engine instancespec.Engine) {
	e.Require(engine.IsValid(), "engine", instancespec.CodeUnknownEngine, "must be redis or dragonfly")
}

// CreateVersion adds a version. If it is the default, no other version of the engine is
// any longer.
func CreateVersion(ctx context.Context, tx *db.Tx, by audit.Source, in VersionInput) (dbgen.Version, error) {
	e, row := edit.Create(), dbgen.Version{ID: naming.NewID(), Status: instancespec.StatusActive}
	if err := in.apply(e, &row, false); err != nil {
		return row, err
	}
	if err := prepareDefault(ctx, tx, row); err != nil {
		return row, err
	}
	created, err := tx.InsertVersion(ctx, dbgen.InsertVersionParams{
		ID: row.ID, Engine: row.Engine, Version: row.Version, Image: row.Image, Status: row.Status, IsDefault: row.IsDefault,
		Notes: row.Notes, LicenseNote: row.LicenseNote, CountsTowardVCPULimit: row.CountsTowardVCPULimit,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, problem.NameTaken(string(row.Engine)+" version", row.Version)
	}
	if err != nil {
		return row, err
	}
	return created, audit.Record(ctx, tx, by.Entry("version.create", versionTarget(created), e.Details()...))
}

// UpdateVersion changes a version. If it becomes the default, no other version of the
// engine is any longer.
func UpdateVersion(ctx context.Context, tx *db.Tx, by audit.Source, id string, in VersionInput) (dbgen.Version, error) {
	if err := tx.LockVersions(ctx); err != nil {
		return dbgen.Version{}, err
	}
	row, err := tx.GetVersion(ctx, id)
	if row, err = edit.Found(row, err, "version"); err != nil {
		return row, err
	}
	inUse, err := tx.IsVersionInUse(ctx, dbgen.IsVersionInUseParams{Engine: string(row.Engine), Version: row.Version})
	if err != nil {
		return row, err
	}
	e := edit.Update()
	if err := in.apply(e, &row, inUse); err != nil || !e.HasChanges() {
		return row, err
	}
	if err := prepareDefault(ctx, tx, row); err != nil {
		return row, err
	}
	row, err = tx.UpdateVersion(ctx, dbgen.UpdateVersionParams{
		ID: id, Image: row.Image, Status: row.Status, IsDefault: row.IsDefault, Notes: row.Notes,
		LicenseNote: row.LicenseNote, CountsTowardVCPULimit: row.CountsTowardVCPULimit,
	})
	if err != nil {
		return row, err
	}
	return row, audit.Record(ctx, tx, by.Entry("version.update", versionTarget(row), e.Details()...))
}

// prepareDefault makes room for a new default, of which each engine has at most one.
func prepareDefault(ctx context.Context, tx *db.Tx, row dbgen.Version) error {
	if err := tx.LockVersions(ctx); err != nil || !row.IsDefault {
		return err
	}
	return tx.ClearDefaultVersion(ctx, dbgen.ClearDefaultVersionParams{Engine: row.Engine, ExceptID: row.ID})
}

func versionTarget(row dbgen.Version) audit.Target {
	return audit.Target{Type: "version", ID: row.ID, Name: string(row.Engine) + " " + row.Version}
}

// SortVersions sorts by engine, and the newest version of each first.
func SortVersions(versions []dbgen.Version) {
	slices.SortStableFunc(versions, func(a, b dbgen.Version) int {
		if a.Engine != b.Engine {
			return strings.Compare(string(a.Engine), string(b.Engine))
		}
		return semver.Compare("v"+b.Version, "v"+a.Version)
	})
}

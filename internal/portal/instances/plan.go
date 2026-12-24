package instances

import (
	"context"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// Warning is something about a request that does not stop it.
type Warning struct {
	Code    string
	Message string
}

// Preview says what would become of a request.
type Preview struct {
	Fields       []instancespec.FieldError // what is wrong with it; empty if it is valid
	Derived      *Derived                  // nil if the request is too incomplete
	Consequences []Consequence             // of an update
	Warnings     []Warning
}

// plan is a request that has been worked out but not carried out.
type plan struct {
	environment dbgen.Environment
	before      *instancespec.InstanceSpec // nil for a new instance
	spec        instancespec.InstanceSpec
	fields      []instancespec.FieldError
	isNameTaken bool
	tooManyCPUs string // what to tell people if the licence does not allow it
	limits      config.DragonflyConfig
}

// planNew works out a request for an instance.
func planNew(ctx context.Context, queries *dbgen.Queries, limits config.DragonflyConfig, in NewInstance) (plan, error) {
	p := plan{limits: limits}
	environment, err := queries.GetEnvironment(ctx, in.EnvironmentID)
	found, err := ifFound(environment, err)
	if err != nil {
		return p, err
	}
	if found != nil {
		p.environment = *found
	}
	team, costCenter, err := ownerNames(ctx, queries, &in.TeamID, &in.CostCenterID)
	if err != nil {
		return p, err
	}
	p.spec = in.spec(p.environment.Name, team, costCenter, p.environment.Settings)
	if err := p.check(ctx, queries, instancespec.ValidateOptions{}); err != nil || len(p.fields) > 0 {
		return p, err
	}
	p.isNameTaken, err = queries.IsInstanceNameTaken(ctx, dbgen.IsInstanceNameTakenParams{
		ClusterID: p.environment.ClusterID, Name: in.Name, Namespace: p.namespace(),
	})
	return p, err
}

// planChange works out a request to change an instance.
func planChange(
	ctx context.Context, queries *dbgen.Queries, limits config.DragonflyConfig, row dbgen.Instance, in Change,
) (plan, error) {
	p := plan{limits: limits, before: row.DesiredSpec}
	var err error
	if p.environment, err = queries.GetEnvironment(ctx, value(row.EnvironmentID)); err != nil {
		return p, err
	}
	var impossible []instancespec.FieldError
	p.spec, impossible = in.apply(*row.DesiredSpec, p.environment.Settings)
	team, costCenter, err := ownerNames(ctx, queries, in.TeamID, in.CostCenterID)
	if err != nil {
		return p, err
	}
	if in.TeamID != nil {
		p.spec.Team = team
	}
	if in.CostCenterID != nil {
		p.spec.CostCenter = costCenter
	}
	if p.isUnchanged() && impossible == nil {
		return p, nil // Even if it would not be valid as something new.
	}
	err = p.check(ctx, queries, instancespec.ValidateOptions{AllowDowngrade: in.AllowDowngrade})
	p.fields = append(impossible, p.fields...)
	return p, err
}

// ownerNames returns the slug of a team and the code of a cost center. One that does not
// exist has no name, which is not valid in a spec.
func ownerNames(ctx context.Context, queries *dbgen.Queries, teamID, costCenterID *string) (slug, code string, err error) {
	if teamID != nil {
		row, err := queries.GetTeam(ctx, *teamID)
		team, err := ifFound(row, err)
		if err != nil {
			return "", "", err
		}
		if team != nil {
			slug = team.Slug
		}
	}
	if costCenterID != nil {
		row, err := queries.GetCostCenter(ctx, *costCenterID)
		costCenter, err := ifFound(row, err)
		if err != nil {
			return "", "", err
		}
		if costCenter != nil {
			code = costCenter.Code
		}
	}
	return slug, code, nil
}

// check validates the spec, and compares it with the licence if it is valid.
func (p *plan) check(ctx context.Context, queries *dbgen.Queries, options instancespec.ValidateOptions) error {
	catalog, err := readCatalog(ctx, queries, p.spec, p.environment)
	if err != nil {
		return err
	}
	p.fields = inRequest(instancespec.Validate(p.spec, p.before, catalog, options), p.before != nil)
	if len(p.fields) > 0 {
		return nil
	}
	p.tooManyCPUs, err = checkLicence(ctx, queries, p.limits, p.before, &p.spec)
	return err
}

func (p *plan) namespace() string {
	return p.environment.Settings.ForEngine(p.spec.Engine).Namespace
}

func (p *plan) isUnchanged() bool {
	return p.before != nil && len(Compare(p.before, &p.spec)) == 0
}

// err returns why the request must be refused, or nil.
func (p *plan) err() error {
	switch {
	case len(p.fields) > 0:
		return problem.Invalid(p.fields...)
	case p.isNameTaken:
		return problem.NameTaken("instance", p.spec.Name)
	case p.tooManyCPUs != "" && p.limits.EnforceLicenseLimit:
		return problem.New(problem.CodeLicenceExceeded, p.tooManyCPUs)
	}
	return nil
}

func (p *plan) warnings() []Warning {
	if p.tooManyCPUs == "" || p.limits.EnforceLicenseLimit {
		return nil
	}
	return []Warning{{Code: string(problem.CodeLicenceExceeded), Message: p.tooManyCPUs}}
}

// preview describes the plan. All that is wrong with it is attached to a field, so that a
// form can show it.
func (p *plan) preview(isEdited, isRenderedAgain bool) Preview {
	preview := Preview{Fields: p.fields, Warnings: p.warnings(), Consequences: []Consequence{}}
	if p.isNameTaken {
		preview.Fields = append(preview.Fields, instancespec.FieldError{
			Field: "name", Code: instancespec.Code(problem.CodeNameTaken), Message: "is taken by another instance in this environment",
		})
	}
	if p.tooManyCPUs != "" && p.limits.EnforceLicenseLimit {
		preview.Fields = append(preview.Fields, instancespec.FieldError{
			Field: "dragonfly.shards", Code: instancespec.Code(problem.CodeLicenceExceeded), Message: p.tooManyCPUs,
		})
	}
	if p.environment.ID != "" {
		preview.Derived = derive(p.spec, p.environment.Settings)
	}
	if p.before != nil {
		preview.Consequences = consequences(*p.before, p.spec, isEdited)
		if isRenderedAgain {
			preview.Consequences = append(preview.Consequences, Consequence{
				Code:    "settings_applied",
				Message: "The current settings of the environment will be applied. Depending on what has changed in them, pods are replaced.",
			})
		}
	}
	return preview
}

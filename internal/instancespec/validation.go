package instancespec

import (
	"fmt"
	"slices"

	"golang.org/x/mod/semver"

	"github.com/jkratz55/nanaki/internal/naming"
)

// ValidateOptions relax individual rules for privileged callers.
type ValidateOptions struct {
	// AllowDowngrade permits a lower version. The API sets it only for platform
	// admins who ask for it.
	AllowDowngrade bool
}

// check is one run of Validate: its inputs and the problems found so far.
type check struct {
	spec     InstanceSpec
	existing *InstanceSpec // nil when creating
	catalog  CatalogView
	opts     ValidateOptions
	problems []FieldError
}

// Validate returns every rule of SPEC §6.5 that spec breaks, or nothing if it is
// valid. existing is the instance's current spec, or nil when creating one.
//
// Limits apply to what a request changes. A value that is the same as in existing
// is not rejected because an admin has since tightened a limit or retired a
// catalog entry; otherwise lowering a memory limit would stop larger instances
// from ever being upgraded. Rules without which an instance cannot run, or its
// manifest cannot be rendered, always apply.
func Validate(spec InstanceSpec, existing *InstanceSpec, catalog CatalogView, opts ValidateOptions) []FieldError {
	c := &check{spec: spec, existing: existing, catalog: catalog, opts: opts}

	if spec.SpecVersion != CurrentSpecVersion {
		c.add("specVersion", CodeUnsupportedSpecVersion, "must be %d", CurrentSpecVersion)
	}
	if err := naming.ValidateInstanceName(spec.Name); err != nil {
		c.add("name", CodeInvalidName, "%s", err)
	}
	checkOwnership(c)
	checkImmutableIdentity(c)
	if !spec.Engine.IsValid() {
		c.add("engine", CodeUnknownEngine, "must be %q or %q", EngineRedis, EngineDragonfly)
		return c.problems // Every remaining rule depends on the engine.
	}
	checkVersion(c)
	checkConfig(c)

	settings, usable := checkEnvironment(c)
	optionsMatch := checkEngineOptions(c)
	if !usable || !optionsMatch {
		return c.problems
	}
	checkSize(c, settings.ForEngine(spec.Engine))
	if spec.TLS && settings.TLS == nil {
		c.add("tls", CodeTLSNotAvailable, "TLS is not available in this environment")
	}
	if spec.Engine == EngineRedis {
		checkRedis(c, settings.Redis)
	} else {
		checkDragonfly(c, settings.Dragonfly)
	}
	return c.problems
}

// add records a problem.
func (c *check) add(field string, code Code, format string, args ...any) {
	c.problems = append(c.problems, FieldError{Field: field, Code: code, Message: fmt.Sprintf(format, args...)})
}

// reported tells whether a problem with field is already on record, so that one
// mistake that breaks two rules is reported once.
func (c *check) reported(field string) bool {
	return slices.ContainsFunc(c.problems, func(p FieldError) bool { return p.Field == field })
}

// changed reports whether a value differs from the existing instance's, which it
// always does when creating. value extracts it from a spec.
func (c *check) changed(value func(InstanceSpec) any) bool {
	return c.existing == nil || value(c.spec) != value(*c.existing)
}

// checkOwnership applies rule V4.
func checkOwnership(c *check) {
	if c.changed(func(s InstanceSpec) any { return s.Team }) {
		if exists, active := c.catalog.Team(c.spec.Team); !exists || !active {
			c.add("team", CodeUnknownTeam, "there is no active team %q", c.spec.Team)
		}
	}
	if c.changed(func(s InstanceSpec) any { return s.CostCenter }) {
		if exists, active := c.catalog.CostCenter(c.spec.CostCenter); !exists || !active {
			c.add("costCenter", CodeUnknownCostCenter, "there is no active cost center %q", c.spec.CostCenter)
		}
	}
}

// checkImmutableIdentity applies rule U1.
func checkImmutableIdentity(c *check) {
	if c.existing == nil {
		return
	}
	for _, field := range []struct {
		name    string
		changed bool
	}{
		{"engine", c.spec.Engine != c.existing.Engine},
		{"name", c.spec.Name != c.existing.Name},
		{"environment", c.spec.Environment != c.existing.Environment},
	} {
		if field.changed {
			c.add(field.name, CodeImmutableField, "cannot be changed after the instance is created")
		}
	}
}

// checkVersion applies rules V5 and U2. A disabled version is refused even when
// unchanged: disabling one is how admins force instances off it.
func checkVersion(c *check) {
	entry, exists := c.catalog.Version(c.spec.Engine, c.spec.Version)
	if !exists {
		c.add("version", CodeUnknownVersion, "%s %q is not offered", c.spec.Engine, c.spec.Version)
		return
	}
	unchanged := !c.changed(func(s InstanceSpec) any { return s.Version })
	selectable := entry.Status == StatusActive || (unchanged && entry.Status == StatusDeprecated)
	if !selectable {
		c.add("version", CodeVersionNotSelectable, "%s %s is %s: choose another version", c.spec.Engine, c.spec.Version, entry.Status)
	}
	if c.existing == nil || c.opts.AllowDowngrade || c.existing.Engine != c.spec.Engine {
		return
	}
	if semver.Compare("v"+c.spec.Version, "v"+c.existing.Version) < 0 {
		c.add("version", CodeDowngradeNotAllowed,
			"cannot go back from %s to %s: the older version may not be able to read the data", c.existing.Version, c.spec.Version)
	}
}

// checkEnvironment applies rule V3. The second result is false if there are no
// settings to validate the rest of the spec against.
func checkEnvironment(c *check) (EnvironmentSettings, bool) {
	settings, exists, active := c.catalog.Environment(c.spec.Environment)
	creating := c.existing == nil
	if !exists || (creating && !active) {
		c.add("environment", CodeUnknownEnvironment, "there is no active environment %q", c.spec.Environment)
		return EnvironmentSettings{}, false
	}
	// Switching an engine off stops new instances; existing ones stay editable.
	if creating && !settings.ForEngine(c.spec.Engine).Enabled {
		c.add("engine", CodeEngineNotEnabled, "%s is not available in this environment", c.spec.Engine)
		return EnvironmentSettings{}, false
	}
	return settings, true
}

// checkEngineOptions applies rules R1 and F1: exactly the options of the chosen
// engine are present.
func checkEngineOptions(c *check) bool {
	redis, dragonfly := c.spec.Redis != nil, c.spec.Dragonfly != nil
	if redis == (c.spec.Engine == EngineRedis) && dragonfly == (c.spec.Engine == EngineDragonfly) {
		return true
	}
	c.add(string(c.spec.Engine), CodeEngineOptionsMismatch,
		"a %s instance needs %s options and no others", c.spec.Engine, c.spec.Engine)
	return false
}

// checkSize applies rules V6 and V7.
func checkSize(c *check, limits EngineSettings) {
	if c.changed(func(s InstanceSpec) any { return s.MemoryMb }) {
		switch {
		case c.spec.MemoryMb < limits.MinMemoryMb || c.spec.MemoryMb > limits.MaxMemoryMb:
			c.add("memoryMb", CodeMemoryOutOfRange, "must be between %d and %d MiB", limits.MinMemoryMb, limits.MaxMemoryMb)
		case limits.MemoryStepMb > 0 && c.spec.MemoryMb%limits.MemoryStepMb != 0:
			c.add("memoryMb", CodeMemoryNotOnStep, "must be a multiple of %d MiB", limits.MemoryStepMb)
		}
	}
	if c.changed(func(s InstanceSpec) any { return s.Replicas }) && !slices.Contains(limits.AllowedReplicas, c.spec.Replicas) {
		c.add("replicas", CodeReplicasNotAllowed, "must be one of %v", limits.AllowedReplicas)
	}
}

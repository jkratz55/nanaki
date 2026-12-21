package instancespec_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
)

func TestValidate_AcceptsValidSpecs(t *testing.T) {
	catalog := instancespectest.NewCatalog()
	for name, spec := range map[string]instancespec.InstanceSpec{
		"redis":     instancespectest.RedisSpec(),
		"dragonfly": instancespectest.DragonflySpec(),
	} {
		t.Run(name, func(t *testing.T) {
			assert.Empty(t, instancespec.Validate(spec, nil, catalog, instancespec.ValidateOptions{}), "creating")
			assert.Empty(t, instancespec.Validate(spec, &spec, catalog, instancespec.ValidateOptions{}), "updating without changes")
		})
	}
}

func TestValidate_CommonRulesOnCreate(t *testing.T) {
	tests := []struct {
		name    string
		spec    func(*instancespec.InstanceSpec)
		catalog func(*instancespectest.Catalog)
		field   string
		code    instancespec.Code
	}{
		{
			name: "V1 unsupported layout", spec: func(s *instancespec.InstanceSpec) { s.SpecVersion = 2 },
			field: "specVersion", code: instancespec.CodeUnsupportedSpecVersion,
		},
		{
			name: "V2 invalid name", spec: func(s *instancespec.InstanceSpec) { s.Name = "orders-haproxy" },
			field: "name", code: instancespec.CodeInvalidName,
		},
		{
			name: "unknown engine", spec: func(s *instancespec.InstanceSpec) { s.Engine = "valkey" },
			field: "engine", code: instancespec.CodeUnknownEngine,
		},
		{
			name: "V3 unknown environment", spec: func(s *instancespec.InstanceSpec) { s.Environment = "nowhere" },
			field: "environment", code: instancespec.CodeUnknownEnvironment,
		},
		{
			name: "V3 inactive environment",
			catalog: func(c *instancespectest.Catalog) {
				entry := c.Environments[instancespectest.Environment]
				entry.Active = false
				c.Environments[instancespectest.Environment] = entry
			},
			field: "environment", code: instancespec.CodeUnknownEnvironment,
		},
		{
			name: "V3 engine switched off",
			catalog: func(c *instancespectest.Catalog) {
				c.ChangeSettings(func(s *instancespec.EnvironmentSettings) { s.Redis.Enabled = false })
			},
			field: "engine", code: instancespec.CodeEngineNotEnabled,
		},
		{
			name: "V4 unknown team", spec: func(s *instancespec.InstanceSpec) { s.Team = "nobody" },
			field: "team", code: instancespec.CodeUnknownTeam,
		},
		{
			name: "V4 inactive team", spec: func(s *instancespec.InstanceSpec) { s.Team = "retired" },
			field: "team", code: instancespec.CodeUnknownTeam,
		},
		{
			name: "V4 inactive cost center", spec: func(s *instancespec.InstanceSpec) { s.CostCenter = "CC-0000" },
			field: "costCenter", code: instancespec.CodeUnknownCostCenter,
		},
		{
			name: "V5 unknown version", spec: func(s *instancespec.InstanceSpec) { s.Version = "1.0.0" },
			field: "version", code: instancespec.CodeUnknownVersion,
		},
		{
			name: "V5 deprecated version", spec: func(s *instancespec.InstanceSpec) { s.Version = "8.10.5" },
			field: "version", code: instancespec.CodeVersionNotSelectable,
		},
		{
			name: "V6 too much memory", spec: func(s *instancespec.InstanceSpec) { s.MemoryMb = 131072; s.Redis.StorageGb = 256 },
			field: "memoryMb", code: instancespec.CodeMemoryOutOfRange,
		},
		{
			name: "V6 too little memory", spec: func(s *instancespec.InstanceSpec) { s.MemoryMb = 0 },
			field: "memoryMb", code: instancespec.CodeMemoryOutOfRange,
		},
		{
			name: "V6 memory between steps", spec: func(s *instancespec.InstanceSpec) { s.MemoryMb = 4000 },
			field: "memoryMb", code: instancespec.CodeMemoryNotOnStep,
		},
		{
			name: "V7 replicas not offered", spec: func(s *instancespec.InstanceSpec) { s.Replicas = 7 },
			field: "replicas", code: instancespec.CodeReplicasNotAllowed,
		},
		{
			name: "V9 no certificate issuer", spec: func(s *instancespec.InstanceSpec) { s.TLS = true },
			field: "tls", code: instancespec.CodeTLSNotAvailable,
		},
		{
			name: "R1 missing engine options", spec: func(s *instancespec.InstanceSpec) { s.Redis = nil },
			field: "redis", code: instancespec.CodeEngineOptionsMismatch,
		},
		{
			name:  "R1 options of the other engine as well",
			spec:  func(s *instancespec.InstanceSpec) { s.Dragonfly = &instancespec.DragonflyOptions{Shards: 1} },
			field: "redis", code: instancespec.CodeEngineOptionsMismatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, catalog := instancespectest.RedisSpec(), instancespectest.NewCatalog()
			if tt.spec != nil {
				tt.spec(&spec)
			}
			if tt.catalog != nil {
				tt.catalog(catalog)
			}

			problems := instancespec.Validate(spec, nil, catalog, instancespec.ValidateOptions{})

			assertOnlyProblem(t, problems, tt.field, tt.code)
		})
	}
}

func TestValidate_AcceptsTLSWithAnIssuer(t *testing.T) {
	spec, catalog := instancespectest.RedisSpec(), instancespectest.NewCatalog()
	spec.TLS = true
	catalog.ChangeSettings(func(s *instancespec.EnvironmentSettings) { s.TLS = &instancespec.TLSSettings{IssuerName: "ca"} })

	assert.Empty(t, instancespec.Validate(spec, nil, catalog, instancespec.ValidateOptions{}))
}

func TestValidate_IdentityIsImmutable(t *testing.T) {
	existing, catalog := instancespectest.RedisSpec(), instancespectest.NewCatalog()
	catalog.Environments["other"] = catalog.Environments[instancespectest.Environment]
	renamed, moved := existing, existing
	renamed.Name = "invoices-cache"
	moved.Environment = "other"

	assertOnlyProblem(t, instancespec.Validate(renamed, &existing, catalog, instancespec.ValidateOptions{}),
		"name", instancespec.CodeImmutableField)
	assertOnlyProblem(t, instancespec.Validate(moved, &existing, catalog, instancespec.ValidateOptions{}),
		"environment", instancespec.CodeImmutableField)

	// Changing the engine breaks other rules as well; it must not panic on the
	// options the old engine did not have.
	converted := instancespectest.DragonflySpec()
	converted.Name = existing.Name
	assert.Contains(t, codes(instancespec.Validate(converted, &existing, catalog, instancespec.ValidateOptions{})),
		instancespec.CodeImmutableField)
}

func TestValidate_VersionChanges(t *testing.T) {
	tests := []struct {
		name     string
		from, to string
		opts     instancespec.ValidateOptions
		want     instancespec.Code // "" when allowed
	}{
		{name: "upgrade", from: "8.10.5", to: "8.12.2"},
		{name: "upgrade is numeric, not alphabetical", from: "8.12.2", to: "8.12.10"},
		{name: "deprecated but unchanged", from: "8.10.5", to: "8.10.5"},
		{name: "disabled although unchanged", from: "8.8.6", to: "8.8.6", want: instancespec.CodeVersionNotSelectable},
		{name: "downgrade", from: "8.12.10", to: "8.12.2", want: instancespec.CodeDowngradeNotAllowed},
		{name: "downgrade by an admin", from: "8.12.10", to: "8.12.2", opts: instancespec.ValidateOptions{AllowDowngrade: true}},
		{
			name: "an admin still cannot choose a deprecated version", from: "8.12.2", to: "8.10.5",
			opts: instancespec.ValidateOptions{AllowDowngrade: true}, want: instancespec.CodeVersionNotSelectable,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			existing, spec := instancespectest.RedisSpec(), instancespectest.RedisSpec()
			existing.Version, spec.Version = tt.from, tt.to

			problems := instancespec.Validate(spec, &existing, instancespectest.NewCatalog(), tt.opts)

			if tt.want == "" {
				assert.Empty(t, problems)
				return
			}
			assertOnlyProblem(t, problems, "version", tt.want)
		})
	}
}

// An admin tightening the rules must not lock existing instances: a memory
// limit lowered below an instance's size would otherwise block its upgrades.
func TestValidate_LimitsApplyOnlyToWhatChanges(t *testing.T) {
	existing := instancespectest.RedisSpec()
	existing.Version = "8.10.5"
	catalog := instancespectest.NewCatalog()
	catalog.Teams[instancespectest.Team] = instancespectest.Entry{}
	catalog.CostCenters[instancespectest.CostCenter] = instancespectest.Entry{}
	delete(catalog.ConfigKeys[instancespec.EngineRedis], "maxmemory-policy")
	entry := catalog.Environments[instancespectest.Environment]
	entry.Active = false
	entry.Settings.Redis.Enabled = false
	entry.Settings.Redis.MaxMemoryMb = 1024
	entry.Settings.Redis.AllowedReplicas = []int{5}
	entry.Settings.Redis.StorageFactor = 10
	catalog.Environments[instancespectest.Environment] = entry

	upgraded := existing
	upgraded.Version = "8.12.2"
	assert.Empty(t, instancespec.Validate(upgraded, &existing, catalog, instancespec.ValidateOptions{}))

	resized := existing
	resized.MemoryMb = 2048
	assert.Contains(t, codes(instancespec.Validate(resized, &existing, catalog, instancespec.ValidateOptions{})),
		instancespec.CodeMemoryOutOfRange, "a value that does change must respect the new limit")
}

func TestValidate_ReportsAllProblemsAtOnce(t *testing.T) {
	spec := instancespectest.RedisSpec()
	spec.Name = "Bad Name"
	spec.Team = "nobody"
	spec.MemoryMb = 100
	spec.Config = map[string]string{"requirepass": "x", "timeout": "soon"}

	problems := instancespec.Validate(spec, nil, instancespectest.NewCatalog(), instancespec.ValidateOptions{})

	assert.Equal(t, []instancespec.Code{
		instancespec.CodeInvalidName, instancespec.CodeUnknownTeam, instancespec.CodeConfigKeyNotAllowed,
		instancespec.CodeConfigValueInvalid, instancespec.CodeMemoryOutOfRange,
	}, codes(problems), "in a stable order")
}

// assertOnlyProblem checks that exactly one rule was broken, and which.
func assertOnlyProblem(t *testing.T, problems []instancespec.FieldError, field string, code instancespec.Code) {
	t.Helper()
	if assert.Len(t, problems, 1) {
		assert.Equal(t, field, problems[0].Field)
		assert.Equal(t, code, problems[0].Code)
		assert.NotEmpty(t, problems[0].Message)
	}
}

func codes(problems []instancespec.FieldError) []instancespec.Code {
	var all []instancespec.Code
	for _, problem := range problems {
		all = append(all, problem.Code)
	}
	return all
}

package instancespectest

import "github.com/jkratz55/nanaki/internal/instancespec"

// Names of the entries in the catalog returned by NewCatalog.
const (
	Environment      = "dev"
	Team             = "payments"
	CostCenter       = "CC-4411"
	RedisVersion     = "8.12.2"
	DragonflyVersion = "2.2.1"
)

// Entry is a catalog entry that is either active or not.
type Entry struct{ Active bool }

// EnvironmentEntry is an environment in a Catalog.
type EnvironmentEntry struct {
	Settings instancespec.EnvironmentSettings
	Active   bool
}

// Catalog is an instancespec.CatalogView backed by maps.
type Catalog struct {
	Environments map[string]EnvironmentEntry
	Versions     map[instancespec.Engine]map[string]instancespec.VersionRef
	Teams        map[string]Entry
	CostCenters  map[string]Entry
	ConfigKeys   map[instancespec.Engine]map[string]instancespec.ConfigKey
}

var _ instancespec.CatalogView = (*Catalog)(nil)

// NewCatalog returns a catalog in which RedisSpec and DragonflySpec are valid.
// Its environment has default settings.
func NewCatalog() *Catalog {
	return &Catalog{
		Environments: map[string]EnvironmentEntry{
			Environment: {Settings: instancespec.DefaultEnvironmentSettings(), Active: true},
		},
		Versions: map[instancespec.Engine]map[string]instancespec.VersionRef{
			instancespec.EngineRedis: versions("public.ecr.aws/docker/library/redis:", map[string]instancespec.Status{
				"8.8.6":      instancespec.StatusDisabled,
				"8.10.5":     instancespec.StatusDeprecated,
				RedisVersion: instancespec.StatusActive,
				"8.12.10":    instancespec.StatusActive,
			}),
			instancespec.EngineDragonfly: versions("docker.dragonflydb.io/dragonflydb/dragonfly:v", map[string]instancespec.Status{
				DragonflyVersion: instancespec.StatusActive,
			}),
		},
		Teams:       map[string]Entry{Team: {Active: true}, "retired": {}},
		CostCenters: map[string]Entry{CostCenter: {Active: true}, "CC-0000": {}},
		ConfigKeys: map[instancespec.Engine]map[string]instancespec.ConfigKey{
			instancespec.EngineRedis: {
				"maxmemory-policy": {
					Key: "maxmemory-policy", Type: instancespec.ValueTypeEnum,
					EnumValues: []string{"noeviction", "allkeys-lru"}, Status: instancespec.StatusActive,
				},
				"timeout": {
					Key: "timeout", Type: instancespec.ValueTypeInt,
					Min: new(int64(0)), Max: new(int64(86400)), Status: instancespec.StatusActive,
				},
				"activedefrag": {
					Key: "activedefrag", Type: instancespec.ValueTypeEnum,
					EnumValues: []string{"yes", "no"}, Status: instancespec.StatusDisabled,
				},
			},
			instancespec.EngineDragonfly: {
				"cache_mode": {Key: "cache_mode", Type: instancespec.ValueTypeBool, Status: instancespec.StatusActive},
			},
		},
	}
}

// versions builds catalog entries whose images are repository plus the version.
func versions(repository string, statuses map[string]instancespec.Status) map[string]instancespec.VersionRef {
	entries := make(map[string]instancespec.VersionRef, len(statuses))
	for version, status := range statuses {
		entries[version] = instancespec.VersionRef{Version: version, Image: repository + version, Status: status}
	}
	return entries
}

// ChangeSettings applies change to the settings of the catalog's environment.
func (c *Catalog) ChangeSettings(change func(*instancespec.EnvironmentSettings)) {
	entry := c.Environments[Environment]
	change(&entry.Settings)
	c.Environments[Environment] = entry
}

// Environment implements instancespec.CatalogView.
func (c *Catalog) Environment(name string) (settings instancespec.EnvironmentSettings, exists, active bool) {
	entry, exists := c.Environments[name]
	return entry.Settings, exists, entry.Active
}

// Version implements instancespec.CatalogView.
func (c *Catalog) Version(engine instancespec.Engine, version string) (instancespec.VersionRef, bool) {
	entry, exists := c.Versions[engine][version]
	return entry, exists
}

// Team implements instancespec.CatalogView.
func (c *Catalog) Team(slug string) (exists, active bool) {
	entry, exists := c.Teams[slug]
	return exists, entry.Active
}

// CostCenter implements instancespec.CatalogView.
func (c *Catalog) CostCenter(code string) (exists, active bool) {
	entry, exists := c.CostCenters[code]
	return exists, entry.Active
}

// ConfigKey implements instancespec.CatalogView.
func (c *Catalog) ConfigKey(engine instancespec.Engine, key string) (instancespec.ConfigKey, bool) {
	entry, exists := c.ConfigKeys[engine][key]
	return entry, exists
}

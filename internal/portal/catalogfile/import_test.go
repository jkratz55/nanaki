package catalogfile

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// example has something of everything, and differs from what the migrations insert.
const example = `
formatVersion: 1
costCenters:
  - {code: CC-4411, name: Payments Platform}
  - {code: CC-1, name: Retired, active: false}
teams:
  - slug: payments
    name: Payments
    defaultCostCenter: CC-4411
    members:
      - {email: lead@example.com, role: owner}
      - {email: dev@example.com, role: member}
  - {slug: empty, name: Nobody, active: false}
versions:
  - {engine: redis, version: 8.14.0, image: "mirror.example.com:5000/redis:8.14.0", default: true, notes: "New"}
  - {engine: redis, version: 8.10.5, image: "mirror.example.com:5000/redis:8.10.5", status: deprecated}
configKeys:
  - {engine: redis, key: maxclients, max: null}
  - {engine: redis, key: maxmemory-policy, enumValues: [noeviction, allkeys-lru]}
  - {engine: redis, key: hz, valueType: int, min: 1, max: 500, status: disabled, description: Timer}
clusters:
  - {name: prod-eastus2, displayName: Production East US 2}
environments:
  - name: prod
    displayName: Production
    cluster: prod-eastus2
    sortOrder: 10
    settings:
      production: true
      redis: {storageFactor: 2.5}
      keyVault: {vaultUrl: "https://kv-prod.vault.azure.net"}
admins:
  - Admin@example.com
`

var by = audit.Source{Actor: audit.System}

func load(t *testing.T, store *db.Store, content string) error {
	t.Helper()
	file, err := Parse([]byte(content))
	require.NoError(t, err)
	_, err = Import(t.Context(), store, by, file)
	return err
}

// Otherwise the only backup would be useless on the day when it is needed.
func TestImport_RestoresWhatIsNotAllowedAnyMore(t *testing.T) {
	old := dbtest.NewStore(t)
	require.NoError(t, load(t, old, `
formatVersion: 1
clusters: [{name: one, displayName: One}, {name: two, displayName: Two}]
environments:
  - {name: first, displayName: First, cluster: one, settings: {keyVault: {vaultUrl: "https://kv-prod.vault.azure.net", secretNamePrefix: a-}}}
  - {name: second, displayName: Second, cluster: two, settings: {keyVault: {vaultUrl: "https://kv-prod.vault.azure.net", secretNamePrefix: b-}}}
`))
	dbtest.Execute(t, old, `UPDATE environments SET settings = jsonb_set(settings, '{keyVault,secretNamePrefix}', '"nanaki-"')`)
	file, err := Export(t.Context(), old)
	require.NoError(t, err)
	file.ConfigKeys = append(file.ConfigKeys, ConfigKey{Engine: instancespec.EngineRedis, Key: "activerehashing", ValueType: new(instancespec.ValueTypeBool)})

	restored := dbtest.NewStore(t)
	warnings, err := Import(t.Context(), restored, by, file)
	require.NoError(t, err)
	require.Len(t, warnings, 2)
	assert.Contains(t, warnings[0], "activerehashing")
	assert.Contains(t, warnings[1], "the environments first and second use the same Key Vault")
	key, err := restored.FindConfigKey(t.Context(), dbgen.FindConfigKeyParams{Engine: instancespec.EngineRedis, Key: "activerehashing"})
	require.NoError(t, err)
	assert.Equal(t, []string{"yes", "no"}, key.EnumValues)
	_, err = Import(t.Context(), restored, by, file)
	require.NoError(t, err, "a second time")
}

func export(t *testing.T, store *db.Store) string {
	t.Helper()
	file, err := Export(t.Context(), store)
	require.NoError(t, err)
	content, err := file.Encode()
	require.NoError(t, err)
	return string(content)
}

func countAuditEntries(t *testing.T, store *db.Store) (count int) {
	t.Helper()
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	require.NoError(t, connection.QueryRow(t.Context(), `SELECT count(*) FROM audit_log`).Scan(&count))
	return count
}

func TestImport_RoundTrip(t *testing.T) {
	original, copied := dbtest.NewStore(t), dbtest.NewStore(t)
	require.NoError(t, load(t, original, example))
	exported := export(t, original)
	require.NoError(t, load(t, copied, exported))
	assert.Equal(t, exported, export(t, copied))

	file, err := Parse([]byte(exported))
	require.NoError(t, err)
	assert.Len(t, file.CostCenters, 2)
	assert.Len(t, file.Teams[1].Members, 2)
	assert.Equal(t, "8.14.0", file.Versions[1].Version, "the newest Redis, after Dragonfly")
	assert.True(t, *file.Versions[1].Default)
	assert.Equal(t, "8.12.2", file.Versions[2].Version)
	assert.False(t, *file.Versions[2].Default, "there is one default")
	assert.Contains(t, *file.Versions[3].Image, "mirror.example.com")
	assert.Equal(t, []string{"Admin@example.com"}, file.Admins)
	for _, key := range file.ConfigKeys {
		if key.Key == "maxclients" {
			assert.Equal(t, int64(100), key.Min.MustGet(), "what the file does not mention stays")
			assert.True(t, key.Max.IsNull())
		}
	}
	settings, err := instancespec.ParseEnvironmentSettings(file.Environments[0].Settings)
	require.NoError(t, err)
	assert.Equal(t, 2.5, settings.Redis.StorageFactor)
	assert.Equal(t, 75, settings.Redis.MaxMemoryPercent, "a default")
	assert.Equal(t, "nanaki-", settings.KeyVault.SecretNamePrefix, "a default")
}

// A backup is needed when something has gone wrong already. Whatever is in the catalog must be
// accepted then, although nobody could enter it like this.
func TestImport_RoundTripOfWhatIsRetired(t *testing.T) {
	original, copied := dbtest.NewStore(t), dbtest.NewStore(t)
	require.NoError(t, load(t, original, example))
	for _, statement := range []string{
		`UPDATE teams SET default_cost_center_id = (SELECT id FROM cost_centers LIMIT 1)`, `UPDATE cost_centers SET active = false`,
		`UPDATE teams SET active = false`, `UPDATE environments SET active = false`,
		`UPDATE versions SET status = 'disabled', is_default = false`,
	} {
		dbtest.Execute(t, original, statement)
	}
	exported := export(t, original)
	assert.Contains(t, exported, "defaultCostCenter:")
	require.NoError(t, load(t, copied, exported))
	assert.Equal(t, exported, export(t, copied))
}

func TestImport_AgainChangesNothing(t *testing.T) {
	store := dbtest.NewStore(t)
	require.NoError(t, load(t, store, example))
	content, entries := export(t, store), countAuditEntries(t, store)
	assert.Positive(t, entries)

	require.NoError(t, load(t, store, example))
	require.NoError(t, load(t, store, content))

	assert.Equal(t, content, export(t, store))
	assert.Equal(t, entries, countAuditEntries(t, store))
}

func TestImport_DeletesNothing(t *testing.T) {
	store := dbtest.NewStore(t)
	require.NoError(t, load(t, store, example))
	before := export(t, store)
	require.NoError(t, load(t, store, "formatVersion: 1\nteams: [{slug: payments, members: []}]"))
	assert.Equal(t, before, export(t, store))
}

func TestImport_ReportsEveryProblemAndChangesNothing(t *testing.T) {
	store := dbtest.NewStore(t)
	before := export(t, store)

	err := load(t, store, `
formatVersion: 1
costCenters:
  - {code: "not valid", name: X}
  - {code: CC-1, name: One}
  - {code: CC-1, name: One again}
teams:
  - {slug: a, name: A, defaultCostCenter: "not valid"}
  - {slug: b, name: B, defaultCostCenter: CC-9, members: [{email: x@example.com, role: owner}]}
  - {slug: c, name: C, members: [{email: x@example.com, role: boss}, {email: nonsense, role: owner}]}
versions:
  - {engine: redis, version: 8.12.2, status: disabled}
  - {engine: redis, version: "8", image: "redis:8"}
configKeys:
  - {engine: redis, key: requirepass, valueType: string}
  - {engine: redis, key: timeout, valueType: string}
clusters:
  - {name: one, displayName: One}
environments:
  - {name: a, displayName: A, cluster: nowhere, settings: {}}
  - {name: b, displayName: B, cluster: one, settings: {mergePolicy: never}}
  - {name: c, displayName: C, cluster: one, settings: {typo: 1}}
  - {name: d, displayName: D, cluster: one, settings: {}}
  - {name: e, displayName: E, cluster: one, settings: {}}
  - {name: f, displayName: F, settings: {}}
`)

	var found *problem.Error
	require.ErrorAs(t, err, &found)
	fields := make([]string, len(found.Fields))
	for i, field := range found.Fields {
		fields[i] = field.Field + " " + string(field.Code)
	}
	assert.Equal(t, []string{
		"costCenters[0].code invalid_value",
		"costCenters[2] duplicate",
		// Not teams[0]: its cost center has been reported.
		"teams[1].defaultCostCenter unknown_cost_center",
		"teams[2].members[0].role invalid_value",
		"teams[2].members[1].email invalid_value",
		"versions[0].default invalid_value",
		"versions[1].version invalid_value",
		"configKeys[0].key config_key_not_allowed",
		"configKeys[1].valueType immutable_field",
		"environments[0].cluster unknown_cluster",
		"environments[1].settings.mergePolicy invalid_setting",
		"environments[2].settings invalid_setting",
		"environments[4] invalid_state",
		"environments[5].cluster required",
	}, fields)
	assert.Equal(t, before, export(t, store))
	assert.Zero(t, countAuditEntries(t, store))
}

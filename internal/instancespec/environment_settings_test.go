package instancespec

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseEnvironmentSettings_EmptyDocumentIsAllDefaults(t *testing.T) {
	got, err := ParseEnvironmentSettings([]byte(`{}`))

	require.NoError(t, err)
	assert.Equal(t, DefaultEnvironmentSettings(), got)
}

// The form of the web application begins with a copy of the defaults.
func TestDefaultEnvironmentSettings_AreThoseOfTheWebApplication(t *testing.T) {
	written, err := os.ReadFile("../../web/src/features/admin/environments/defaultSettings.json")
	require.NoError(t, err)

	want := DefaultEnvironmentSettings()
	want.TLS = new(defaultTLSSettings())
	want.KeyVault = new(defaultKeyVaultSettings())
	document, err := json.Marshal(want)
	require.NoError(t, err)
	assert.JSONEq(t, string(document), string(written))
}

func TestParseEnvironmentSettings_OverridesOnlyWhatIsPresent(t *testing.T) {
	got, err := ParseEnvironmentSettings([]byte(`{
		"mergePolicy": "approval",
		"networkPolicy": {"monitoringNamespaces": []},
		"tls": {"issuerName": "internal-ca"},
		"keyVault": {"vaultUrl": "https://kv-prod.vault.azure.net"},
		"redis": {"enabled": false, "allowedReplicas": [3], "cpuLimitMillis": 2000}
	}`))

	require.NoError(t, err)
	want := DefaultEnvironmentSettings()
	want.MergePolicy = MergePolicyApproval
	want.NetworkPolicy.MonitoringNamespaces = []string{}
	want.TLS = &TLSSettings{
		IssuerKind: "ClusterIssuer", IssuerName: "internal-ca", IssuerGroup: "cert-manager.io",
		Duration: "8760h", RenewBefore: "720h", ClusterDomain: "cluster.local",
	}
	want.KeyVault = &KeyVaultSettings{
		VaultURL: "https://kv-prod.vault.azure.net", SecretNamePrefix: "nanaki-", DeletionPolicy: "Delete",
	}
	want.Redis.Enabled = false
	want.Redis.AllowedReplicas = []int{3}
	want.Redis.CPULimitMillis = new(2000)
	assert.Equal(t, want, got)
}

func TestParseEnvironmentSettings_NullTurnsOptionalSectionsOff(t *testing.T) {
	got, err := ParseEnvironmentSettings([]byte(`{"tls": null, "keyVault": null}`))

	require.NoError(t, err)
	assert.Nil(t, got.TLS)
	assert.Nil(t, got.KeyVault)
}

func TestParseEnvironmentSettings_RoundTrips(t *testing.T) {
	original := DefaultEnvironmentSettings()
	original.TLS = new(defaultTLSSettings())
	document, err := json.Marshal(original)
	require.NoError(t, err)

	got, err := ParseEnvironmentSettings(document)

	require.NoError(t, err)
	assert.Equal(t, original, got)
}

func TestParseEnvironmentSettings_Errors(t *testing.T) {
	for name, document := range map[string]string{
		"not JSON":              `{`,
		"unknown key":           `{"redis": {"maxMemory": 5}}`,
		"wrong type":            `{"redis": {"maxMemoryMb": "5"}}`,
		"unknown key, optional": `{"tls": {"issuer": "x"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseEnvironmentSettings([]byte(document))
			require.ErrorContains(t, err, "parse environment settings")
		})
	}
}

// The database has settings that were written by older and, after a rollback, newer releases.
func TestEnvironmentSettings_UnmarshalJSON(t *testing.T) {
	var settings EnvironmentSettings
	require.NoError(t, json.Unmarshal([]byte(`{"mergePolicy": "approval", "ofTheFuture": 1, "redis": {"enabled": false}, "tls": {"issuerName": "ca"}}`), &settings))
	want := DefaultEnvironmentSettings()
	want.MergePolicy, want.Redis.Enabled = MergePolicyApproval, false
	want.TLS = new(defaultTLSSettings())
	want.TLS.IssuerName = "ca"
	assert.Equal(t, want, settings)
	require.Error(t, json.Unmarshal([]byte(`{"redis": 1}`), &settings))
}

func TestEnvironmentSettings_ForEngine(t *testing.T) {
	settings := DefaultEnvironmentSettings()

	assert.Equal(t, "redis", settings.ForEngine(EngineRedis).Namespace)
	assert.Equal(t, "dragonfly", settings.ForEngine(EngineDragonfly).Namespace)
}

func TestParseEnvironmentSettings_ListsAreNeverNull(t *testing.T) {
	settings, err := ParseEnvironmentSettings([]byte(`{"networkPolicy": {"monitoringNamespaces": null}}`))
	require.NoError(t, err)
	assert.NotNil(t, settings.NetworkPolicy.MonitoringNamespaces)
	assert.Empty(t, settings.NetworkPolicy.MonitoringNamespaces)
}

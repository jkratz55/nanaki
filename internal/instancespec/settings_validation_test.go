package instancespec

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// completeSettings returns valid settings with every optional section present.
func completeSettings() EnvironmentSettings {
	settings := DefaultEnvironmentSettings()
	settings.TLS = new(defaultTLSSettings())
	settings.TLS.IssuerName = "internal-ca"
	settings.KeyVault = new(defaultKeyVaultSettings())
	settings.KeyVault.VaultURL = "https://kv-prod.vault.azure.net"
	settings.Dragonfly.TieringEnabled = true
	settings.Redis.GrafanaURLTemplate = "https://grafana.example.com/d/redis?var-ns={{namespace}}&var-name={{name}}"
	return settings
}

func TestValidateSettings_AcceptsValidSettings(t *testing.T) {
	assert.Empty(t, ValidateSettings(DefaultEnvironmentSettings()), "a new environment must be valid as it is")
	assert.Empty(t, ValidateSettings(completeSettings()))
}

func TestValidateSettings_ReportsTheField(t *testing.T) {
	tests := []struct {
		field  string
		change func(*EnvironmentSettings)
	}{
		{"mergePolicy", func(s *EnvironmentSettings) { s.MergePolicy = "never" }},
		{"networkPolicy.monitoringNamespaces[1]", func(s *EnvironmentSettings) {
			s.NetworkPolicy.MonitoringNamespaces = []string{"monitoring", "Not Valid"}
		}},
		{"networkPolicy.monitoringPodSelector", func(s *EnvironmentSettings) {
			s.NetworkPolicy.MonitoringPodSelector = map[string]string{"app": "not valid"}
		}},
		{"networkPolicy.nanakiNamespace", func(s *EnvironmentSettings) { s.NetworkPolicy.NanakiNamespace = "" }},
		{"networkPolicy.dragonflyOperatorNamespace", func(s *EnvironmentSettings) { s.NetworkPolicy.DragonflyOperatorNamespace = "" }},
		{"tls.issuerName", func(s *EnvironmentSettings) { s.TLS.IssuerName = "" }},
		{"tls.issuerGroup", func(s *EnvironmentSettings) { s.TLS.IssuerGroup = "" }},
		{"tls.issuerKind", func(s *EnvironmentSettings) { s.TLS.IssuerKind = "Vault" }},
		{"tls.duration", func(s *EnvironmentSettings) { s.TLS.Duration = "365d" }},
		{"tls.renewBefore", func(s *EnvironmentSettings) { s.TLS.RenewBefore = "0s" }},
		{"tls.renewBefore", func(s *EnvironmentSettings) { s.TLS.RenewBefore = "8760h" }},
		{"tls.clusterDomain", func(s *EnvironmentSettings) { s.TLS.ClusterDomain = "" }},
		{"keyVault.vaultUrl", func(s *EnvironmentSettings) { s.KeyVault.VaultURL = "http://example.com" }},
		{"keyVault.secretNamePrefix", func(s *EnvironmentSettings) { s.KeyVault.SecretNamePrefix = "nanaki_" }},
		{"keyVault.secretNamePrefix", func(s *EnvironmentSettings) {
			s.KeyVault.SecretNamePrefix = strings.Repeat("a", maxSecretNamePrefix+1)
		}},
		{"keyVault.deletionPolicy", func(s *EnvironmentSettings) { s.KeyVault.DeletionPolicy = "delete" }},
		{"redis.namespace", func(s *EnvironmentSettings) { s.Redis.Namespace = "Redis" }},
		{"redis.storageClassName", func(s *EnvironmentSettings) { s.Redis.StorageClassName = "" }},
		{"redis.memoryStepMb", func(s *EnvironmentSettings) { s.Redis.MemoryStepMb = 0 }},
		{"redis.minMemoryMb", func(s *EnvironmentSettings) { s.Redis.MinMemoryMb = 0 }},
		{"redis.maxMemoryMb", func(s *EnvironmentSettings) { s.Redis.MaxMemoryMb = 1 }},
		{"redis.defaultReplicas", func(s *EnvironmentSettings) { s.Redis.DefaultReplicas = 7 }},
		{"redis.allowedReplicas", func(s *EnvironmentSettings) { s.Redis.AllowedReplicas = []int{3, 4} }},
		{"redis.allowedReplicas", func(s *EnvironmentSettings) { s.Redis.AllowedReplicas = []int{3, 9} }},
		{"redis.grafanaUrlTemplate", func(s *EnvironmentSettings) { s.Redis.GrafanaURLTemplate = "javascript:alert(1)" }},
		{"redis.storageFactor", func(s *EnvironmentSettings) { s.Redis.StorageFactor = 0 }},
		{"redis.maxMemoryPercent", func(s *EnvironmentSettings) { s.Redis.MaxMemoryPercent = 100 }},
		{"redis.cpuRequestMillis", func(s *EnvironmentSettings) { s.Redis.CPURequestMillis = 0 }},
		{"redis.cpuLimitMillis", func(s *EnvironmentSettings) { s.Redis.CPULimitMillis = new(100) }},
		{"redis.proxyReplicas", func(s *EnvironmentSettings) { s.Redis.ProxyReplicas = 1 }},
		{"dragonfly.namespace", func(s *EnvironmentSettings) { s.Dragonfly.Namespace = s.Redis.Namespace }},
		{"dragonfly.allowedReplicas", func(s *EnvironmentSettings) { s.Dragonfly.AllowedReplicas = []int{0, 2} }},
		{"dragonfly.maxShards", func(s *EnvironmentSettings) { s.Dragonfly.MaxShards = 0 }},
		{"dragonfly.minMemoryPerShardMb", func(s *EnvironmentSettings) { s.Dragonfly.MinMemoryPerShardMb = -1 }},
		{"dragonfly.snapshotStorageFactor", func(s *EnvironmentSettings) { s.Dragonfly.SnapshotStorageFactor = 1 }},
		{"dragonfly.tieringStorageClassName", func(s *EnvironmentSettings) { s.Dragonfly.TieringStorageClassName = "" }},
		{"dragonfly.maxTieringStorageGb", func(s *EnvironmentSettings) { s.Dragonfly.MaxTieringStorageGb = 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			settings := completeSettings()
			tt.change(&settings)

			problems := ValidateSettings(settings)

			require.Len(t, problems, 1, "one mistake must be reported once: %v", problems)
			assert.Equal(t, tt.field, problems[0].Field)
			assert.Equal(t, CodeInvalidSetting, problems[0].Code)
			assert.NotEmpty(t, problems[0].Message)
		})
	}
}

func TestValidateSettings_IgnoresLimitsOfWhatIsSwitchedOff(t *testing.T) {
	settings := DefaultEnvironmentSettings()
	settings.Redis = RedisSettings{EngineSettings: EngineSettings{Namespace: "redis"}}
	settings.Dragonfly = DragonflySettings{EngineSettings: EngineSettings{Namespace: "dragonfly"}}
	settings.NetworkPolicy = NetworkPolicySettings{}

	assert.Empty(t, ValidateSettings(settings))
}

func TestValidateSettings_AcceptsATighterSnapshotFactor(t *testing.T) {
	settings := DefaultEnvironmentSettings()
	settings.Dragonfly.SnapshotStorageFactor = 1.2

	assert.Empty(t, ValidateSettings(settings))
}

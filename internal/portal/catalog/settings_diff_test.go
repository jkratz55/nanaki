package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
)

func TestCompareSettings(t *testing.T) {
	before, after := instancespec.DefaultEnvironmentSettings(), instancespec.DefaultEnvironmentSettings()
	differences, err := compareSettings(before, after)
	require.NoError(t, err)
	assert.Empty(t, differences)

	after.Redis.AllowedReplicas = []int{3}
	after.Redis.CPULimitMillis = new(900)
	after.KeyVault = &instancespec.KeyVaultSettings{VaultURL: "https://kv-prod.vault.azure.net"}
	differences, err = compareSettings(before, after)
	require.NoError(t, err)
	assert.Equal(t, []audit.Detail{
		audit.Change("settings.keyVault.deletionPolicy", "", `""`),
		audit.Change("settings.keyVault.secretNamePrefix", "", `""`),
		audit.Change("settings.keyVault.vaultUrl", "", `"https://kv-prod.vault.azure.net"`),
		audit.Change("settings.redis.allowedReplicas", "[3,5]", "[3]"),
		audit.Change("settings.redis.cpuLimitMillis", "null", "900"),
	}, differences)
}

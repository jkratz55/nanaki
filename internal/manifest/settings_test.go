package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

func TestKeyVault_IsOptional(t *testing.T) {
	assert.Nil(t, keyVault(nil, "orders-cache"))
	got := keyVault(&instancespec.KeyVaultSettings{VaultURL: "https://kv.vault.azure.net", SecretNamePrefix: "dev-", DeletionPolicy: "Delete"}, "orders-cache")
	assert.Equal(t, "dev-orders-cache", got.SecretName)
}

func TestMebibytes(t *testing.T) {
	for n, want := range map[int]string{256: "256Mi", 1024: "1Gi", 1536: "1536Mi", 65536: "64Gi"} {
		got := mebibytes(n)
		assert.Equal(t, want, got.String())
		assert.Zero(t, got.Cmp(resource.MustParse(want)))
	}
}

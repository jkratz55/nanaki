package keyvault

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLocation_IsSame(t *testing.T) {
	location := Location{VaultURL: "https://my-vault.vault.azure.net", SecretName: "nanaki-orders"}
	for name, test := range map[string]struct {
		other Location
		want  bool
	}{
		"itself":             {location, true},
		"in capitals":        {Location{"https://My-Vault.vault.azure.net", "Nanaki-Orders"}, true},
		"with a final slash": {Location{"https://my-vault.vault.azure.net/", "nanaki-orders"}, true},
		"another vault":      {Location{"https://other.vault.azure.net", "nanaki-orders"}, false},
		"another name":       {Location{"https://my-vault.vault.azure.net", "nanaki-sessions"}, false},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, test.want, location.IsSame(test.other)) })
	}
}

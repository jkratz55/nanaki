package keyvault

import (
	"testing"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

func TestSecret_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Secret{Password: secret.New("hunter2")}, "hunter2")
}

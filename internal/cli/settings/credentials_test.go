package settings

import (
	"testing"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

func TestCredentials_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Credentials{AccessToken: secret.New("hunter2"), RefreshToken: secret.New("hunter2")}, "hunter2")
}

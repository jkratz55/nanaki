package cli

import (
	"testing"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

func TestFixedToken_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, fixedToken{secret.New("hunter2")}, "hunter2")
}

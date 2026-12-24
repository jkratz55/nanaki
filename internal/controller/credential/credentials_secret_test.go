package credential

import (
	"testing"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

func TestPasswords_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, passwords{current: secret.New("hunter2"), previous: secret.New("hunter2"), next: secret.New("hunter2")}, "hunter2")
}

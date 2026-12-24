package sealing

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

func TestCredentials_Seal(t *testing.T) {
	credentials, keys := Credentials{Password: secret.New(plain)}, newTestKeyPair(t)
	for _, size := range []int{0, 31, 33} {
		_, err := credentials.Seal(make([]byte, size))
		require.ErrorIs(t, err, ErrKeySize)
	}
	first, err := credentials.Seal(keys.PublicKey())
	require.NoError(t, err)
	second, err := credentials.Seal(keys.PublicKey())
	require.NoError(t, err)
	assert.NotEqual(t, first, second, "nobody can tell that the password is the same")
}

func TestCredentials_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Credentials{Password: secret.New("hunter2")}, "hunter2")
}

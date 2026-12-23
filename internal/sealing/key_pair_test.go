package sealing

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"

	"github.com/jkratz55/nanaki/internal/secret"
)

const plain = "hunter2-<&>\"-do-not-print"

func newTestKeyPair(t *testing.T) *KeyPair {
	t.Helper()
	keys, err := NewKeyPair()
	require.NoError(t, err)
	return keys
}

func TestKeyPair_Open(t *testing.T) {
	keys := newTestKeyPair(t)
	sealed, err := Credentials{Username: "default", Password: secret.New(plain), PasswordVersion: 7}.Seal(keys.PublicKey())
	require.NoError(t, err)
	assert.NotContains(t, string(sealed), "hunter2")

	opened, err := keys.Open(sealed)
	require.NoError(t, err)
	assert.Equal(t, "default", opened.Username)
	assert.Equal(t, plain, opened.Password.Reveal())
	assert.EqualValues(t, 7, opened.PasswordVersion)
	assert.NotContains(t, fmt.Sprintf("%v %+v %#v", opened, opened, opened), "hunter2")

	_, err = newTestKeyPair(t).Open(sealed)
	require.Error(t, err, "it is not for everybody")
	sealed[len(sealed)-1] ^= 1
	_, err = keys.Open(sealed)
	require.Error(t, err)
	_, err = keys.Open(nil)
	require.Error(t, err)
}

func TestKeyPair_Open_DoesNotRepeatWhatItCannotRead(t *testing.T) {
	keys := newTestKeyPair(t)
	sealed, err := box.SealAnonymous(nil, []byte(`{"password": 12345, "hunter2"`), keys.public, rand.Reader)
	require.NoError(t, err)
	_, err = keys.Open(sealed)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "hunter2")
}

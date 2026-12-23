package sealing

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"

	"golang.org/x/crypto/nacl/box"

	"github.com/jkratz55/nanaki/internal/secret"
)

// KeySize is the size of a public key in bytes.
const KeySize = 32

// ErrKeySize means that something is not a public key.
var ErrKeySize = errors.New("a public key has 32 bytes")

// Credentials are what a client needs to sign in to an instance.
type Credentials struct {
	Username string
	Password secret.Value
	// PasswordVersion is 0 if Nanaki does not manage the password.
	PasswordVersion int64
}

// plaintext is the form in which Credentials are sealed. Nothing else may use it, because
// it does not hide the password.
type plaintext struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	PasswordVersion int64  `json:"passwordVersion"`
}

// Seal returns the credentials in a form that only the owner of the public key can read.
func (c Credentials) Seal(publicKey []byte) ([]byte, error) {
	if len(publicKey) != KeySize {
		return nil, ErrKeySize
	}
	document, err := json.Marshal(plaintext{Username: c.Username, Password: c.Password.Reveal(), PasswordVersion: c.PasswordVersion})
	if err != nil {
		return nil, fmt.Errorf("encode the credentials: %w", err)
	}
	defer clear(document)
	return box.SealAnonymous(nil, document, (*[KeySize]byte)(publicKey), rand.Reader)
}

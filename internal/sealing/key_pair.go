package sealing

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"

	"golang.org/x/crypto/nacl/box"

	"github.com/jkratz55/nanaki/internal/secret"
)

// KeyPair opens what was sealed for it. It is meant for a single request and is kept in
// memory only.
type KeyPair struct {
	public, private *[KeySize]byte
}

// NewKeyPair returns a KeyPair that nobody else has.
func NewKeyPair() (*KeyPair, error) {
	public, private, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate a key pair: %w", err)
	}
	return &KeyPair{public: public, private: private}, nil
}

// PublicKey returns the key to seal with, which is no secret.
func (k *KeyPair) PublicKey() []byte {
	return k.public[:]
}

// Open returns the credentials that were sealed for this KeyPair.
func (k *KeyPair) Open(sealed []byte) (Credentials, error) {
	document, ok := box.OpenAnonymous(nil, sealed, k.public, k.private)
	if !ok {
		return Credentials{}, errors.New("the credentials were not sealed for this key, or were changed")
	}
	defer clear(document)
	var opened plaintext
	if err := json.Unmarshal(document, &opened); err != nil {
		// The error could quote the document.
		return Credentials{}, errors.New("the sealed credentials are not in the expected form")
	}
	return Credentials{Username: opened.Username, Password: secret.New(opened.Password), PasswordVersion: opened.PasswordVersion}, nil
}

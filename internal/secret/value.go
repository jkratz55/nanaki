package secret

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"strings"
)

// redacted replaces the plaintext wherever a Value is formatted or encoded.
const redacted = "[REDACTED]"

// Value is a sensitive string. The zero Value is empty.
//
// The plaintext is held behind a pointer on purpose. fmt cannot call methods on
// a Value stored in an unexported struct field; it falls back to printing the
// field by reflection. A pointer nested in a struct prints as an address, where
// a plain string would print the secret.
type Value struct {
	plaintext *string
}

// New wraps plaintext.
func New(plaintext string) Value {
	return Value{plaintext: &plaintext}
}

// Reveal returns the plaintext. Every call site is a place where the secret
// leaves this package's protection, so keep them few and close to the point of use.
func (v Value) Reveal() string {
	if v.plaintext == nil {
		return ""
	}
	return *v.plaintext
}

// IsEmpty reports whether there is no plaintext.
func (v Value) IsEmpty() bool {
	return v.Reveal() == ""
}

// Equal compares two secrets in constant time. The == operator compares
// pointers and must not be used.
func (v Value) Equal(other Value) bool {
	return subtle.ConstantTimeCompare([]byte(v.Reveal()), []byte(other.Reveal())) == 1
}

// HideIn removes the plaintext from the text of an error. Servers often repeat
// an argument they refuse. An error that does not contain it is returned as it is.
func (v Value) HideIn(err error) error {
	if err == nil || v.IsEmpty() || !strings.Contains(err.Error(), v.Reveal()) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), v.Reveal(), redacted))
}

// Format implements fmt.Formatter. It covers every verb; with String alone,
// verbs that do not apply to strings (such as %d) would print the fields.
func (Value) Format(state fmt.State, _ rune) {
	// A failed write to a fmt.State has nowhere to be reported.
	_, _ = io.WriteString(state, redacted)
}

// String implements fmt.Stringer, which zap.Stringer and zap.Any use.
func (Value) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (Value) GoString() string { return redacted }

// MarshalJSON implements json.Marshaler, which zap.Reflect uses.
func (Value) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

// MarshalText implements encoding.TextMarshaler.
func (Value) MarshalText() ([]byte, error) { return []byte(redacted), nil }

package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"unicode/utf8"
)

// maxUserAgent limits what a client can make the Portal store with every request.
const maxUserAgent = 512

// Entry describes something that was done, or attempted.
type Entry struct {
	Actor  Actor
	Action string // such as instance.create
	Target Target
	// What the entry belongs to, for finding it. Empty where it does not apply.
	InstanceID string
	TeamID     string
	ClusterID  string
	Details    []Detail
	Origin     Origin
}

// Actor is who did it.
type Actor struct {
	UserID string // empty for System
	Email  string
}

// System is the Actor of what the Portal does by itself.
var System = Actor{Email: "system"}

// Target is what it was done to.
type Target struct {
	Type string // such as instance, change_request or team
	ID   string
	Name string
}

// Origin is the request that asked for it. It is empty for what the Portal does by
// itself.
type Origin struct {
	RequestID string
	SourceIP  netip.Addr
	UserAgent string
}

// NewOrigin describes a request. An address that cannot be read is left out.
func NewOrigin(requestID, sourceIP, userAgent string) Origin {
	address, _ := netip.ParseAddr(sourceIP)
	return Origin{RequestID: requestID, SourceIP: address, UserAgent: userAgent}
}

// Source is on whose behalf, and through which request, something is changed.
type Source struct {
	Actor  Actor
	Origin Origin
}

// Entry returns an Entry about what the source has done.
func (s Source) Entry(action string, target Target, details ...Detail) Entry {
	return Entry{Actor: s.Actor, Action: action, Target: target, Details: details, Origin: s.Origin}
}

// Detail is a named fact about an entry. Value and Change create it.
type Detail struct {
	key   string
	value any
}

// plain are the types a Detail can hold. They exclude secret.Value, and structs and
// maps, which could contain more than the caller has thought of.
type plain interface {
	~string | ~[]string | ~bool | ~int | ~int32 | ~int64 | ~float64
}

// Value returns a Detail that holds value.
func Value[T plain](key string, value T) Detail {
	return Detail{key: key, value: value}
}

// Change returns a Detail that says what a value was before and what it is now.
func Change[T plain](key string, before, after T) Detail {
	return Detail{key: key, value: struct {
		Before T `json:"before"`
		After  T `json:"after"`
	}{before, after}}
}

// encode returns details as a JSON object.
func encode(details []Detail) ([]byte, error) {
	object := make(map[string]any, len(details))
	for _, detail := range details {
		if _, found := object[detail.key]; found {
			return nil, fmt.Errorf("two details are called %q", detail.key)
		}
		object[detail.key] = detail.value
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return nil, err
	}
	// PostgreSQL refuses the character NUL, even escaped. A client could otherwise
	// keep what it does out of the audit log by sending one.
	return bytes.ReplaceAll(encoded, []byte(`\u0000`), []byte(`\ufffd`)), nil
}

// storable makes text acceptable to PostgreSQL, which refuses invalid UTF-8 and NUL.
func storable(text string) string {
	const replacement = string(utf8.RuneError)
	return strings.ReplaceAll(strings.ToValidUTF8(text, replacement), "\x00", replacement)
}

// userAgent returns the storable beginning of a User-Agent header.
func userAgent(header string) string {
	return storable(header[:min(len(header), maxUserAgent)])
}

package naming

import "uuid"

// NewID returns a new identifier for a database row or a protocol message. It is
// a version 7 UUID, which sorts by creation time and so keeps index inserts local.
func NewID() string {
	return uuid.NewV7().String()
}

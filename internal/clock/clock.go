package clock

import "time"

// Clock tells the current time.
type Clock interface {
	Now() time.Time
}

// System is the Clock backed by the operating system.
type System struct{}

// Now returns the current time in UTC, which is how Nanaki stores and
// transmits every timestamp.
func (System) Now() time.Time {
	return time.Now().UTC()
}

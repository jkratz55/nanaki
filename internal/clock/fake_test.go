package clock

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// Fake must be usable wherever production code accepts a Clock.
var _ Clock = (*Fake)(nil)

func TestFake_MovesOnlyWhenTold(t *testing.T) {
	start := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	fake := NewFake(start)

	assert.Equal(t, start, fake.Now())
	assert.Equal(t, start, fake.Now(), "reading the clock must not move it")

	fake.Advance(90 * time.Second)
	assert.Equal(t, start.Add(90*time.Second), fake.Now())

	fake.Advance(-time.Minute)
	assert.Equal(t, start.Add(30*time.Second), fake.Now())

	later := start.Add(24 * time.Hour)
	fake.Set(later)
	assert.Equal(t, later, fake.Now())
}

func TestNewFake_NormalisesToUTC(t *testing.T) {
	zone := time.FixedZone("UTC-5", -5*60*60)

	fake := NewFake(time.Date(2026, 12, 21, 10, 0, 0, 0, zone))

	assert.Equal(t, time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC), fake.Now())
}

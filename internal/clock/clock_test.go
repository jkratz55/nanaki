package clock

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSystem_NowIsCurrentAndUTC(t *testing.T) {
	before := time.Now()
	got := System{}.Now()
	after := time.Now()

	assert.False(t, got.Before(before), "clock is behind the system time")
	assert.False(t, got.After(after), "clock is ahead of the system time")
	assert.Equal(t, time.UTC, got.Location())
}

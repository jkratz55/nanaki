package stream

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func assertAbout(t *testing.T, want, got time.Duration) {
	t.Helper()
	assert.InDelta(t, want.Seconds(), got.Seconds(), jitter*want.Seconds()+1e-6)
}

func TestBackoff_Next(t *testing.T) {
	var b backoff
	for _, seconds := range []int{1, 2, 4, 8, 16, 32, 60, 60} {
		assertAbout(t, time.Duration(seconds)*time.Second, b.next(0))
	}
	assertAbout(t, maxPause, b.next(healthyAfter-time.Second))
	assertAbout(t, minPause, b.next(healthyAfter))
	assertAbout(t, 2*minPause, b.next(0))
}

func TestBackoff_Next_KeepsAgentsApart(t *testing.T) {
	different := map[time.Duration]bool{}
	for range 10 {
		different[new(backoff).next(0)] = true
	}
	assert.Greater(t, len(different), 5)
}

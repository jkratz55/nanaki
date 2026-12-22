package stream

import (
	"math/rand/v2"
	"time"
)

const (
	minPause = time.Second
	maxPause = time.Minute
	// jitter is by how much a pause varies either way. It keeps the Agents apart when
	// all of them have lost the Portal at once.
	jitter = 0.2
	// healthyAfter is how long a session must have lasted for the pauses to start over.
	// Two Agents for one cluster replace each other at once, and must not do so quickly.
	healthyAfter = time.Minute
)

// backoff decides how long to wait before connecting again.
type backoff struct {
	pause time.Duration // the next one, without jitter
}

// next returns how long to wait after a session that lasted for the given time, which
// is 0 if the Portal did not accept the Agent.
func (b *backoff) next(lasted time.Duration) time.Duration {
	if b.pause == 0 || lasted >= healthyAfter {
		b.pause = minPause
	}
	pause := time.Duration(float64(b.pause) * (1 - jitter + 2*jitter*rand.Float64())) //nolint:gosec // Not a secret.
	b.pause = min(2*b.pause, maxPause)
	return pause
}

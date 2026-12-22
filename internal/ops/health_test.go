package ops

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestHealth_Problems(t *testing.T) {
	health := NewHealth()
	assert.Equal(t, []string{"starting"}, health.problems(t.Context()))

	var databaseError error
	health.Started(
		Check{Name: "notifications", Run: func(context.Context) error { return databaseError }},
		Check{Name: "database", Run: func(context.Context) error { return databaseError }},
	)
	assert.Empty(t, health.problems(t.Context()))
	databaseError = errors.New("gone")
	assert.Equal(t, []string{"database: gone", "notifications: gone"}, health.problems(t.Context()))

	databaseError = nil
	health.Stopping()
	assert.Equal(t, []string{"stopping"}, health.problems(t.Context()))
	health.Started()
	assert.Equal(t, []string{"stopping"}, health.problems(t.Context()), "there is no way back")
}

func TestHealth_Problems_DoesNotWaitForever(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		health := NewHealth()
		health.Started(Check{Name: "database", Run: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }})
		start := time.Now()

		assert.Equal(t, []string{"database: context deadline exceeded"}, health.problems(t.Context()))

		assert.Equal(t, checkTimeout, time.Since(start))
	})
}

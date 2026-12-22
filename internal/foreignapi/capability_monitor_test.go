package foreignapi

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap/zaptest"
)

func TestCapabilityMonitor_StopsOnlyForAChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		// The API server cannot be reached after the first hour. After the second,
		// something was installed.
		discover := func() (bool, error) {
			switch elapsed := time.Since(start); {
			case elapsed <= time.Hour:
				return false, nil
			case elapsed <= 2*time.Hour:
				return false, errors.New("connection refused")
			default:
				return true, nil
			}
		}
		monitor := NewCapabilityMonitor(discover, false, 5*time.Minute, zaptest.NewLogger(t))
		assert.ErrorIs(t, monitor.Start(t.Context()), ErrCapabilitiesChanged)
		assert.Equal(t, 2*time.Hour+5*time.Minute, time.Since(start))
	})
}

func TestCapabilityMonitor_EndsWithTheProgram(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	discover := func() (bool, error) { return true, nil }
	assert.NoError(t, NewCapabilityMonitor(discover, false, time.Hour, zaptest.NewLogger(t)).Start(ctx))
}

package metrics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRange_Window(t *testing.T) {
	now := time.Date(2026, 12, 22, 14, 41, 47, 5, time.FixedZone("EST", -5*3600))
	at := func(day, hour, minute, second int) time.Time {
		return time.Date(2026, 12, day, hour, minute, second, 0, time.UTC)
	}
	tests := []struct {
		name     string
		length   Range
		interval time.Duration
		want     Window
		points   int
	}{
		{"1h", LastHour, 30 * time.Second, Window{at(22, 18, 41, 30), at(22, 19, 41, 30), 30 * time.Second}, 120},
		{"6h", LastSixHours, 30 * time.Second, Window{at(22, 13, 40, 0), at(22, 19, 40, 0), 2 * time.Minute}, 180},
		{"24h", LastDay, 30 * time.Second, Window{at(21, 19, 40, 0), at(22, 19, 40, 0), 5 * time.Minute}, 288},
		{"7d", LastWeek, 30 * time.Second, Window{at(15, 19, 30, 0), at(22, 19, 30, 0), 30 * time.Minute}, 336},
		{"many samples", LastHour, time.Second, Window{at(22, 18, 41, 30), at(22, 19, 41, 30), 30 * time.Second}, 120},
		{"few samples", LastSixHours, 10 * time.Minute, Window{at(22, 13, 40, 0), at(22, 19, 40, 0), 10 * time.Minute}, 36},
		{"broken seconds", LastHour, 59500 * time.Millisecond, Window{at(22, 18, 41, 0), at(22, 19, 41, 0), time.Minute}, 60},
		{"hardly any samples", LastHour, 2 * time.Hour, Window{at(22, 16, 0, 0), at(22, 18, 0, 0), 2 * time.Hour}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			window := tt.length.Window(now, tt.interval)
			assert.Equal(t, tt.want, window)
			starts := window.Starts()
			assert.Len(t, starts, tt.points)
			assert.Equal(t, window.From, starts[0])
			assert.Equal(t, window.To, starts[len(starts)-1].Add(window.Step))
		})
	}
	exact := at(22, 12, 0, 0)
	assert.Equal(t, exact, LastWeek.Window(exact, 0).To)
}

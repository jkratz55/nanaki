package metrics

import "time"

// minStep is the least time between two points of a chart.
const minStep = 30 * time.Second

// Range is how far back a chart goes.
type Range struct {
	length, step time.Duration
}

// The ranges that charts can have (SPEC §13.9).
var (
	LastHour     = Range{time.Hour, minStep}
	LastSixHours = Range{6 * time.Hour, 2 * time.Minute}
	LastDay      = Range{oneDay, 5 * time.Minute}
	LastWeek     = Range{7 * oneDay, 30 * time.Minute}
)

// Window is a time from From until before To, divided into steps.
type Window struct {
	From, To time.Time
	Step     time.Duration
}

// Window returns the latest complete steps of the range. A step is no shorter than the
// interval between two samples, because there would be steps without any. It starts at a
// multiple of itself, so that the points of a chart stay the same while time goes on.
func (r Range) Window(now time.Time, interval time.Duration) Window {
	step := max(r.step, interval)
	if rest := step % time.Second; rest > 0 {
		step += time.Second - rest
	}
	epoch := time.Unix(0, 0).UTC()
	to := epoch.Add(now.Sub(epoch) / step * step)
	return Window{From: to.Add(-max(1, r.length/step) * step), To: to, Step: step}
}

// Starts returns when each step starts.
func (w Window) Starts() []time.Time {
	var starts []time.Time
	for start := w.From; start.Before(w.To); start = start.Add(w.Step) {
		starts = append(starts, start)
	}
	return starts
}

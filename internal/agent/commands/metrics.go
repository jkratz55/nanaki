package commands

import (
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
)

// metrics are the Prometheus metrics about commands (SPEC §11.11).
type metrics struct {
	finished *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func newMetrics(registerer prometheus.Registerer) metrics {
	factory := promauto.With(registerer)
	return metrics{
		finished: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_agent_commands_total", Help: "Commands from the Portal that have ended.",
		}, []string{"type", "status"}),
		duration: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name: "nanaki_agent_command_duration_seconds", Help: "Time from the arrival of a command to its end.",
			Buckets: []float64{.01, .05, .25, 1, 5, 30, 120, 300, 900, 1800, 2700},
		}, []string{"type"}),
	}
}

func (m metrics) record(operation engine.Operation, status agentpb.CommandResult_Status, duration time.Duration) {
	name := strings.ToLower(strings.TrimPrefix(status.String(), "STATUS_"))
	m.finished.WithLabelValues(string(operation), name).Inc()
	m.duration.WithLabelValues(string(operation)).Observe(duration.Seconds())
}

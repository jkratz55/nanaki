package operations

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// metrics are the Prometheus metrics about operations (SPEC §18.2).
type metrics struct {
	finished *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func newMetrics(registerer prometheus.Registerer) metrics {
	factory := promauto.With(registerer)
	return metrics{
		finished: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_operations_total", Help: "Operations that have ended, by how.",
		}, []string{"kind", "status"}),
		duration: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name: "nanaki_portal_operation_duration_seconds", Help: "Time from the request for an operation to its end.",
			Buckets: []float64{.05, .25, 1, 5, 30, 120, 300, 900, 1800, 2700},
		}, []string{"kind"}),
	}
}

func (m metrics) record(operation dbgen.Operation) {
	m.finished.WithLabelValues(operation.Kind, operation.Status).Inc()
	if operation.FinishedAt != nil {
		m.duration.WithLabelValues(operation.Kind).Observe(operation.FinishedAt.Sub(operation.CreatedAt).Seconds())
	}
}

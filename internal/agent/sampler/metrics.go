package sampler

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// metrics are the Prometheus metrics about sampling (SPEC §11.11).
type metrics struct {
	duration prometheus.Histogram
	failures *prometheus.CounterVec
}

func newMetrics(registerer prometheus.Registerer) metrics {
	factory := promauto.With(registerer)
	return metrics{
		duration: factory.NewHistogram(prometheus.HistogramOpts{
			Name: "nanaki_agent_sample_duration_seconds", Help: "How long it takes to sample one instance.",
			Buckets: prometheus.ExponentialBuckets(0.005, 2, 12), // up to 10 seconds
		}),
		failures: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_agent_sample_failures_total", Help: "Samples for which no master answered, by kind of instance.",
		}, []string{"kind"}),
	}
}

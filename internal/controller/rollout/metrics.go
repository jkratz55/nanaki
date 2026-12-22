package rollout

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// metrics are the Prometheus metrics about rollouts (SPEC §8.14).
type metrics struct {
	duration  prometheus.Histogram
	failovers *prometheus.CounterVec
}

func newMetrics(registerer prometheus.Registerer) *metrics {
	factory := promauto.With(registerer)
	return &metrics{
		duration: factory.NewHistogram(prometheus.HistogramOpts{
			Name:    "nanaki_controller_rollout_duration_seconds",
			Help:    "Time from the first outdated pod until every pod was replaced and ready.",
			Buckets: prometheus.ExponentialBuckets(30, 2, 9), // up to two hours
		}),
		failovers: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_controller_failovers_total",
			Help: "Failovers the Controller asked for, by result: succeeded or failed.",
		}, []string{"result"}),
	}
}

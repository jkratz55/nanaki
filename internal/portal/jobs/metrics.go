package jobs

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// result is how one run of a job went.
type result string

const (
	resultSucceeded result = "succeeded"
	resultFailed    result = "failed"
	resultSkipped   result = "skipped" // another replica was running the job
)

// metrics are the Prometheus metrics about jobs (SPEC §18.2).
type metrics struct {
	runs     *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func newMetrics(registerer prometheus.Registerer) *metrics {
	factory := promauto.With(registerer)
	return &metrics{
		runs: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_job_runs_total",
			Help: "Runs of background jobs, by job and result (succeeded, failed, skipped).",
		}, []string{"job", "result"}),
		duration: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "nanaki_portal_job_duration_seconds",
			Help:    "How long background jobs took. Skipped runs are not included.",
			Buckets: prometheus.ExponentialBuckets(0.005, 4, 9), // 5 ms to 5.5 minutes
		}, []string{"job", "result"}),
	}
}

func (m *metrics) record(job string, r result, duration time.Duration) {
	m.runs.WithLabelValues(job, string(r)).Inc()
	if r != resultSkipped {
		m.duration.WithLabelValues(job, string(r)).Observe(duration.Seconds())
	}
}

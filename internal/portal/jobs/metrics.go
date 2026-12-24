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
	runs        *prometheus.CounterVec
	duration    *prometheus.HistogramVec
	lastSuccess *prometheus.GaugeVec
	interval    *prometheus.GaugeVec
}

func newMetrics(registerer prometheus.Registerer) *metrics {
	factory := promauto.With(registerer)
	return &metrics{
		runs: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_job_runs_total",
			Help: "Runs of background jobs, by name and result (succeeded, failed, skipped).",
		}, []string{"name", "result"}),
		duration: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "nanaki_portal_job_duration_seconds",
			Help:    "How long background jobs took. Skipped runs are not included.",
			Buckets: prometheus.ExponentialBuckets(0.005, 4, 9), // 5 ms to 5.5 minutes
		}, []string{"name", "result"}),
		lastSuccess: factory.NewGaugeVec(prometheus.GaugeOpts{
			Name: "nanaki_portal_job_last_success_timestamp_seconds",
			Help: "When this replica last finished a background job without an error, or when it started.",
		}, []string{"name"}),
		interval: factory.NewGaugeVec(prometheus.GaugeOpts{
			Name: "nanaki_portal_job_interval_seconds",
			Help: "Time between two runs of a background job. With it, one alert is enough for all jobs.",
		}, []string{"name"}),
	}
}

// register makes a job known before its first run, so that one that never succeeds is noticed.
func (m *metrics) register(job Job) {
	m.interval.WithLabelValues(job.Name).Set(job.Every.Seconds())
	m.lastSuccess.WithLabelValues(job.Name).SetToCurrentTime()
}

func (m *metrics) record(job string, r result, duration time.Duration) {
	m.runs.WithLabelValues(job, string(r)).Inc()
	if r == resultSucceeded {
		m.lastSuccess.WithLabelValues(job).SetToCurrentTime()
	}
	if r != resultSkipped {
		m.duration.WithLabelValues(job, string(r)).Observe(duration.Seconds())
	}
}

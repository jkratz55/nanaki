package gitops

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// metrics are the Prometheus metrics about change requests (SPEC §18.2).
type metrics struct {
	current     *prometheus.GaugeVec
	transitions *prometheus.CounterVec
	untilMerged *prometheus.HistogramVec
	untilThere  prometheus.Histogram
}

func newMetrics(registerer prometheus.Registerer) *metrics {
	factory := promauto.With(registerer)
	return &metrics{
		current: factory.NewGaugeVec(prometheus.GaugeOpts{
			Name: "nanaki_portal_change_requests",
			Help: "Change requests that are not closed yet, by status. Every replica reports all of them.",
		}, []string{"status"}),
		transitions: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_change_request_transitions_total",
			Help: "Changes of the status of a change request that the GitOps worker made.",
		}, []string{"from", "to"}),
		untilMerged: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "nanaki_portal_change_request_merge_seconds",
			Help:    "Time from the creation of a change request until it was merged, by merge policy.",
			Buckets: prometheus.ExponentialBuckets(1, 4, 10), // 1 second to 3 days
		}, []string{"policy"}),
		untilThere: factory.NewHistogram(prometheus.HistogramOpts{
			Name:    "nanaki_portal_change_request_apply_seconds",
			Help:    "Time from the merge of a change request until it had arrived in the cluster.",
			Buckets: prometheus.ExponentialBuckets(1, 2, 12), // 1 second to 34 minutes
		}),
	}
}

func (m *metrics) count(rows []dbgen.CountChangesInProgressRow) {
	counts := map[Status]int64{}
	for _, row := range rows {
		counts[Status(row.Status)] = row.Count
	}
	for _, status := range inProgress {
		m.current.WithLabelValues(string(status)).Set(float64(counts[status]))
	}
}

// record notes that a change request, which is now as in after, was in another status.
func (m *metrics) record(from Status, after dbgen.ChangeRequest) {
	m.transitions.WithLabelValues(string(from), after.Status).Inc()
	switch {
	case Status(after.Status) == StatusMerged && after.MergedAt != nil:
		m.untilMerged.WithLabelValues(after.MergePolicy).Observe(seconds(after.CreatedAt, *after.MergedAt))
	case Status(after.Status) == StatusApplied && after.MergedAt != nil && after.AppliedAt != nil:
		m.untilThere.Observe(seconds(*after.MergedAt, *after.AppliedAt))
	}
}

func seconds(from, to time.Time) float64 { return to.Sub(from).Seconds() }

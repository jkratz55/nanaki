package redisinstance

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
)

// metrics are the Prometheus metrics about instances (SPEC §8.14).
type metrics struct {
	phase *prometheus.GaugeVec
}

func newMetrics(registerer prometheus.Registerer, chartVersion string) *metrics {
	factory := promauto.With(registerer)
	factory.NewGaugeVec(prometheus.GaugeOpts{
		Name: "nanaki_controller_chart_info",
		Help: "Version of the embedded redis-ha chart. Always 1.",
	}, []string{"chart_version"}).WithLabelValues(chartVersion).Set(1)
	return &metrics{phase: factory.NewGaugeVec(prometheus.GaugeOpts{
		Name: "nanaki_redisinstance_phase",
		Help: "Phase of a RedisInstance. 1 for the current phase; there is no series for the others.",
	}, []string{"instance_namespace", "name", "phase"})}
}

// setPhase replaces the series of an instance.
func (m *metrics) setPhase(instance client.ObjectKey, phase v1alpha1.RedisInstancePhase) {
	m.forget(instance)
	m.phase.WithLabelValues(instance.Namespace, instance.Name, string(phase)).Set(1)
}

// forget removes the series of an instance that no longer exists.
func (m *metrics) forget(instance client.ObjectKey) {
	m.phase.DeletePartialMatch(prometheus.Labels{"instance_namespace": instance.Namespace, "name": instance.Name})
}

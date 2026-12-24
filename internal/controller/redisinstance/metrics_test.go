package redisinstance

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/api/v1alpha1"
)

func TestMetrics_HaveOneSeriesPerInstance(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := newMetrics(registry, "4.52.0")
	metrics.setPhase(request("orders").NamespacedName, v1alpha1.PhasePending)
	metrics.setPhase(request("orders").NamespacedName, v1alpha1.PhaseReady)
	metrics.setPhase(request("sessions").NamespacedName, v1alpha1.PhaseDegraded)
	metrics.forget(request("sessions").NamespacedName)
	assert.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP nanaki_controller_chart_info Version of the embedded redis-ha chart. Always 1.
# TYPE nanaki_controller_chart_info gauge
nanaki_controller_chart_info{chart_version="4.52.0"} 1
# HELP nanaki_redisinstance_phase Phase of a RedisInstance. 1 for the current phase; there is no series for the others.
# TYPE nanaki_redisinstance_phase gauge
nanaki_redisinstance_phase{instance_namespace="redis",name="orders",phase="Ready"} 1
`)))
}

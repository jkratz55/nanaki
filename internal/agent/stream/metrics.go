package stream

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// clientMetrics are the Prometheus metrics about the connection (SPEC §11.11).
type clientMetrics struct {
	connected  prometheus.Gauge
	reconnects prometheus.Counter
}

func newClientMetrics(registerer prometheus.Registerer) clientMetrics {
	factory := promauto.With(registerer)
	return clientMetrics{
		connected: factory.NewGauge(prometheus.GaugeOpts{
			Name: "nanaki_agent_connected", Help: "1 while the Portal accepts this Agent, otherwise 0.",
		}),
		reconnects: factory.NewCounter(prometheus.CounterOpts{
			Name: "nanaki_agent_reconnects_total", Help: "Attempts to connect to the Portal after the first.",
		}),
	}
}

// outboxMetrics are the Prometheus metrics about waiting messages (SPEC §11.11).
type outboxMetrics struct {
	depth   *prometheus.GaugeVec
	dropped prometheus.Counter
}

func newOutboxMetrics(registerer prometheus.Registerer) outboxMetrics {
	factory := promauto.With(registerer)
	return outboxMetrics{
		depth: factory.NewGaugeVec(prometheus.GaugeOpts{
			Name: "nanaki_agent_outbox_depth", Help: "Messages waiting to be sent to the Portal.",
		}, []string{"lane"}),
		dropped: factory.NewCounter(prometheus.CounterOpts{
			Name: "nanaki_agent_metrics_dropped_total", Help: "Metric batches discarded because too many were waiting.",
		}),
	}
}

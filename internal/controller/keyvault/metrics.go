package keyvault

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// metrics are the Prometheus metrics about Key Vault (SPEC §8.14).
type metrics struct {
	requests *prometheus.CounterVec
}

func newMetrics(registerer prometheus.Registerer) *metrics {
	return &metrics{requests: promauto.With(registerer).NewCounterVec(prometheus.CounterOpts{
		Name: "nanaki_controller_keyvault_requests_total",
		Help: "Requests to Azure Key Vault, by operation (get, set, delete, recover) and result (succeeded, declined, failed).",
	}, []string{"operation", "result"})}
}

// count records a request. That a secret does not exist, or that its name is taken by
// a deleted one, is a normal answer and must not look like trouble.
func (m *metrics) count(operation string, err error) {
	result := "succeeded"
	switch {
	case hasStatus(err, http.StatusNotFound), hasStatus(err, http.StatusConflict):
		result = "declined"
	case err != nil:
		result = "failed"
	}
	m.requests.WithLabelValues(operation, result).Inc()
}

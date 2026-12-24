package credential

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
)

// metrics are the Prometheus metrics about credentials (SPEC §8.14).
type metrics struct {
	notSynced *prometheus.GaugeVec
}

func newMetrics(registerer prometheus.Registerer) *metrics {
	return &metrics{notSynced: promauto.With(registerer).NewGaugeVec(prometheus.GaugeOpts{
		Name: "nanaki_controller_keyvault_not_synced",
		Help: "1 for every instance whose password should be in Azure Key Vault and is not, by the reason. " +
			"There is no series for the others.",
	}, []string{"instance_namespace", "name", "reason"})}
}

// observe replaces the series of a credential. Failed requests would not be enough: that a
// secret belongs to somebody else, or that nobody can sign in, is noticed without any.
func (m *metrics) observe(credential *v1alpha1.InstanceCredential) {
	m.forget(client.ObjectKeyFromObject(credential))
	synced := meta.FindStatusCondition(credential.Status.Conditions, v1alpha1.ConditionKeyVaultSynced)
	if synced != nil && synced.Status != metav1.ConditionTrue {
		m.notSynced.WithLabelValues(credential.Namespace, credential.Name, synced.Reason).Set(1)
	}
}

// forget removes the series of a credential that no longer exists.
func (m *metrics) forget(credential client.ObjectKey) {
	m.notSynced.DeletePartialMatch(prometheus.Labels{"instance_namespace": credential.Namespace, "name": credential.Name})
}

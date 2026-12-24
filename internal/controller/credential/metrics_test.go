package credential

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/keyvault"
)

func TestMetrics_Observe(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := newMetrics(registry)
	observe := func(name string, status metav1.ConditionStatus, reason string) {
		credential := &v1alpha1.InstanceCredential{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: name}}
		if reason != "" {
			setCondition(credential, v1alpha1.ConditionKeyVaultSynced, status, reason, "")
		}
		metrics.observe(credential)
	}
	observe("orders", metav1.ConditionFalse, keyvault.ReasonRequestFailed)
	observe("orders", metav1.ConditionFalse, keyvault.ReasonOwnedByOther)
	observe("repaired", metav1.ConditionFalse, keyvault.ReasonRequestFailed)
	observe("repaired", metav1.ConditionTrue, reasonSynced)
	observe("deleted", metav1.ConditionFalse, keyvault.ReasonRequestFailed)
	metrics.forget(client.ObjectKey{Namespace: "redis", Name: "deleted"})
	observe("without-vault", metav1.ConditionTrue, "")
	assert.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP nanaki_controller_keyvault_not_synced 1 for every instance whose password should be in Azure Key Vault and is not, by the reason. There is no series for the others.
# TYPE nanaki_controller_keyvault_not_synced gauge
nanaki_controller_keyvault_not_synced{instance_namespace="redis",name="orders",reason="SecretOwnedByOther"} 1
`)))
}

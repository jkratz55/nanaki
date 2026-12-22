package chart

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

// A rule with no peers allows everyone, so an empty list in the configuration
// must remove the rule instead.
func TestNetworkPolicies_EmptyListsAllowNobody(t *testing.T) {
	instance := redistest.NewInstance(func(i *v1alpha1.RedisInstance) {
		i.Spec.NetworkPolicy = &v1alpha1.NetworkPolicySpec{Enabled: true}
	})
	objects, err := networkPolicies(instance, "nanaki-system")
	require.NoError(t, err)
	require.Len(t, objects, 2)
	for i, rules := range []int{2, 1} {
		ingress := readPolicy(t, objects[i]).Spec.Ingress
		assert.Len(t, ingress, rules)
		for _, rule := range ingress {
			assert.NotEmpty(t, rule.From)
		}
	}
}

func TestNetworkPolicies_NarrowsMonitoringToPods(t *testing.T) {
	instance := redistest.NewInstance(redistest.WithNetworkPolicy, func(i *v1alpha1.RedisInstance) {
		i.Spec.NetworkPolicy.MonitoringPodSelector = map[string]string{"app": "prometheus"}
	})
	objects, err := networkPolicies(instance, "nanaki-system")
	require.NoError(t, err)
	for _, object := range objects {
		ingress := readPolicy(t, object).Spec.Ingress
		monitoring := ingress[len(ingress)-1]
		require.Len(t, monitoring.From, 1, "both selectors belong to one peer, or either would be enough")
		assert.Equal(t, "monitoring", monitoring.From[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"])
		assert.Equal(t, "prometheus", monitoring.From[0].PodSelector.MatchLabels["app"])
	}
}

func readPolicy(t *testing.T, object *unstructured.Unstructured) *networkingv1.NetworkPolicy {
	t.Helper()
	policy, err := foreignapi.FromUnstructured[networkingv1.NetworkPolicy](object)
	require.NoError(t, err)
	return policy
}

package chart

import (
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

// Metrics ports of the chart's exporter and HAProxy.
const (
	portRedisMetrics = 9121
	portProxyMetrics = 9101
)

// networkPolicies builds the policies of SPEC §8.11: applications reach HAProxy,
// and only the instance's own pods and Nanaki reach Redis and Sentinel.
func networkPolicies(instance *v1alpha1.RedisInstance, controllerNamespace string) ([]*unstructured.Unstructured, error) {
	spec := instance.Spec.NetworkPolicy
	ownPods := networkingv1.NetworkPolicyPeer{PodSelector: &metav1.LabelSelector{
		MatchLabels: map[string]string{naming.LabelInstance: instance.Name},
	}}
	anyNamespace := networkingv1.NetworkPolicyPeer{NamespaceSelector: &metav1.LabelSelector{}}
	administrators := namespacePeers(append([]string{controllerNamespace}, spec.AdminNamespaces...), nil)
	monitoring := namespacePeers(spec.MonitoringNamespaces, spec.MonitoringPodSelector)

	redis := ingressPolicy(naming.RedisServerNetworkPolicy(instance.Name), instance.Name, naming.ComponentRedis,
		ingressRule([]networkingv1.NetworkPolicyPeer{ownPods}, naming.PortPrimary, naming.PortSentinel),
		ingressRule(administrators, naming.PortPrimary, naming.PortSentinel),
		ingressRule(monitoring, portRedisMetrics),
	)
	proxy := ingressPolicy(naming.RedisProxyNetworkPolicy(instance.Name), instance.Name, naming.ComponentProxy,
		ingressRule([]networkingv1.NetworkPolicyPeer{anyNamespace}, naming.PortPrimary, naming.PortReadOnly),
		ingressRule(monitoring, portProxyMetrics),
	)
	var objects []*unstructured.Unstructured
	for _, policy := range []*networkingv1.NetworkPolicy{redis, proxy} {
		object, err := foreignapi.ToUnstructured(policy)
		if err != nil {
			return nil, err
		}
		objects = append(objects, object)
	}
	return objects, nil
}

// ingressPolicy selects the pods of one component. Rules that are nil are left
// out.
func ingressPolicy(name, instance, component string, rules ...*networkingv1.NetworkPolicyIngressRule) *networkingv1.NetworkPolicy {
	policy := &networkingv1.NetworkPolicy{
		TypeMeta:   metav1.TypeMeta{APIVersion: networkingv1.SchemeGroupVersion.String(), Kind: "NetworkPolicy"},
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{
				naming.LabelInstance:  instance,
				naming.LabelComponent: component,
			}},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
		},
	}
	for _, rule := range rules {
		if rule != nil {
			policy.Spec.Ingress = append(policy.Spec.Ingress, *rule)
		}
	}
	return policy
}

// ingressRule returns nil if there are no peers, because Kubernetes takes a rule
// without peers to allow every source.
func ingressRule(peers []networkingv1.NetworkPolicyPeer, ports ...int) *networkingv1.NetworkPolicyIngressRule {
	if len(peers) == 0 {
		return nil
	}
	rule := &networkingv1.NetworkPolicyIngressRule{From: peers}
	for _, port := range ports {
		rule.Ports = append(rule.Ports, networkingv1.NetworkPolicyPort{Port: new(intstr.FromInt(port))})
	}
	return rule
}

// namespacePeers returns one peer per namespace, narrowed to the pods with the
// given labels if there are any.
func namespacePeers(namespaces []string, podLabels map[string]string) []networkingv1.NetworkPolicyPeer {
	var peers []networkingv1.NetworkPolicyPeer
	for _, namespace := range namespaces {
		peer := networkingv1.NetworkPolicyPeer{NamespaceSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{corev1.LabelMetadataName: namespace},
		}}
		if len(podLabels) > 0 {
			peer.PodSelector = &metav1.LabelSelector{MatchLabels: podLabels}
		}
		peers = append(peers, peer)
	}
	return peers
}

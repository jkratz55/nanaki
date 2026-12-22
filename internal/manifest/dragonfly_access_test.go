package manifest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networkingv1 "k8s.io/api/networking/v1"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

// A rule without peers lets everyone in, and port 9999 asks for no password.
func TestDragonflyNetworkPolicy_AdminPortIsNeverOpenToEveryone(t *testing.T) {
	const adminPort = 9999
	settings := map[string]func(*instancespec.NetworkPolicySettings){
		"default":         func(*instancespec.NetworkPolicySettings) {},
		"nobody monitors": func(s *instancespec.NetworkPolicySettings) { s.MonitoringNamespaces = []string{} },
		"nil":             func(s *instancespec.NetworkPolicySettings) { s.MonitoringNamespaces = nil },
		"selector without namespaces": func(s *instancespec.NetworkPolicySettings) {
			s.MonitoringNamespaces, s.MonitoringPodSelector = nil, map[string]string{"a": "b"}
		},
		"nothing at all": func(s *instancespec.NetworkPolicySettings) { *s = instancespec.NetworkPolicySettings{Enabled: true} },
	}
	for name, change := range settings {
		t.Run(name, func(t *testing.T) {
			in := minimal(instancespec.EngineDragonfly)
			change(&in.env.NetworkPolicy)
			policy := dragonflyNetworkPolicy(in)
			assert.Equal(t, []networkingv1.PolicyType{networkingv1.PolicyTypeIngress}, policy.Spec.PolicyTypes)
			assert.Equal(t, map[string]string{"nanaki.jkratz55.github.io/instance": "session-store"}, policy.Spec.PodSelector.MatchLabels)
			require.Len(t, policy.Spec.Ingress, 2)
			for _, rule := range policy.Spec.Ingress {
				require.Len(t, rule.Ports, 1)
				require.NotEmpty(t, rule.From)
				if rule.Ports[0].Port.IntValue() != adminPort {
					continue
				}
				for _, peer := range rule.From {
					selectsSome := peer.PodSelector != nil && len(peer.PodSelector.MatchLabels) > 0 ||
						peer.NamespaceSelector != nil && len(peer.NamespaceSelector.MatchLabels) > 0
					assert.True(t, selectsSome, "%v", peer)
				}
			}
		})
	}
}

func TestMonitoringPeers(t *testing.T) {
	settings := instancespec.NetworkPolicySettings{MonitoringNamespaces: []string{"a", "b"}}
	peers := monitoringPeers(settings)
	require.Len(t, peers, 2)
	assert.Equal(t, namespacePeer("a"), peers[0])
	assert.Equal(t, "b", peers[1].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"])

	// Both selectors have to be in one peer. As two, they would let in every pod of the
	// namespace, and such pods in Dragonfly's own.
	settings.MonitoringPodSelector = map[string]string{"app": "prometheus"}
	for _, peer := range monitoringPeers(settings) {
		assert.Equal(t, settings.MonitoringPodSelector, peer.PodSelector.MatchLabels)
		assert.Len(t, peer.NamespaceSelector.MatchLabels, 1)
	}
}

func TestDragonflyCertificate_Names(t *testing.T) {
	in := full(instancespec.EngineDragonfly)
	in.env.TLS.ClusterDomain = "k8s.example.com"
	in.spec.Name = strings.Repeat("a", 40)

	in.env.Dragonfly.Namespace = strings.Repeat("n", 19) // 40 + 1 + 19 + 4 = 64
	certificate, err := dragonflyCertificate(in)
	require.NoError(t, err)
	assert.Len(t, certificate.Spec.CommonName, 64)

	in.env.Dragonfly.Namespace += "n"
	certificate, err = dragonflyCertificate(in)
	require.NoError(t, err)
	assert.Empty(t, certificate.Spec.CommonName, "X.509 allows 64 characters")
	service := in.spec.Name + "." + in.env.Dragonfly.Namespace
	assert.Equal(t, []string{in.spec.Name, service, service + ".svc", service + ".svc.k8s.example.com"}, certificate.Spec.DNSNames)
}

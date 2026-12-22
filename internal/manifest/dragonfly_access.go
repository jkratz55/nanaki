package manifest

import (
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

// maxCommonName is the limit of X.509.
const maxCommonName = 64

// dragonflyCertificate asks cert-manager for a certificate for the names of the
// Service, which the operator names after the instance.
func dragonflyCertificate(in input) (*foreignapi.Certificate, error) {
	settings := *in.env.TLS
	duration, renewBefore, err := certificateLifetime(settings)
	if err != nil {
		return nil, err
	}
	certificate := &foreignapi.Certificate{
		TypeMeta: metav1.TypeMeta{
			APIVersion: foreignapi.CertificateGVK.GroupVersion().String(), Kind: foreignapi.CertificateGVK.Kind,
		},
		ObjectMeta: in.objectMeta(naming.Certificate(in.spec.Name)),
		Spec: foreignapi.CertificateSpec{
			SecretName: naming.CertificateSecret(in.spec.Name),
			// By these labels, the Controller finds the Secret of a deleted instance.
			SecretTemplate: &foreignapi.ObjectMetadata{Labels: in.objectLabels()},
			DNSNames:       naming.ServiceDNSNames(in.spec.Name, in.namespace(), settings.ClusterDomain),
			Usages:         []string{"server auth"},
			PrivateKey:     &foreignapi.CertificatePrivateKey{Algorithm: "RSA", Size: 2048, RotationPolicy: "Always"},
			Duration:       duration,
			RenewBefore:    renewBefore,
			IssuerRef: foreignapi.CertificateIssuerReference{
				Group: settings.IssuerGroup, Kind: settings.IssuerKind, Name: settings.IssuerName,
			},
		},
	}
	// Clients check the DNS names, so a name that is too long can be left out.
	if name := in.spec.Name + "." + in.namespace() + ".svc"; len(name) <= maxCommonName {
		certificate.Spec.CommonName = name
	}
	return certificate, nil
}

// dragonflyNetworkPolicy lets everyone in the cluster connect as a client, and only
// those that need it to the admin port, which asks for no password (SPEC §9.4).
func dragonflyNetworkPolicy(in input) *networkingv1.NetworkPolicy {
	settings := in.env.NetworkPolicy
	ownPods := metav1.LabelSelector{MatchLabels: map[string]string{naming.LabelInstance: in.spec.Name}}
	// A rule without peers would let everyone in. The instance's own pods are always one.
	administrators := []networkingv1.NetworkPolicyPeer{
		{PodSelector: &ownPods},
		namespacePeer(settings.DragonflyOperatorNamespace),
		namespacePeer(settings.NanakiNamespace),
	}
	administrators = append(administrators, monitoringPeers(settings)...)
	return &networkingv1.NetworkPolicy{
		TypeMeta:   metav1.TypeMeta{APIVersion: networkingv1.SchemeGroupVersion.String(), Kind: "NetworkPolicy"},
		ObjectMeta: in.objectMeta(naming.DragonflyNetworkPolicy(in.spec.Name)),
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: ownPods,
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress: []networkingv1.NetworkPolicyIngressRule{
				{
					Ports: []networkingv1.NetworkPolicyPort{tcpPort(naming.PortPrimary)},
					From:  []networkingv1.NetworkPolicyPeer{{NamespaceSelector: &metav1.LabelSelector{}}},
				},
				{
					Ports: []networkingv1.NetworkPolicyPort{tcpPort(naming.PortDragonflyAdmin)},
					From:  administrators,
				},
			},
		},
	}
}

func tcpPort(number int) networkingv1.NetworkPolicyPort {
	return networkingv1.NetworkPolicyPort{Protocol: new(corev1.ProtocolTCP), Port: new(intstr.FromInt(number))}
}

func namespacePeer(namespace string) networkingv1.NetworkPolicyPeer {
	return networkingv1.NetworkPolicyPeer{NamespaceSelector: &metav1.LabelSelector{
		MatchLabels: map[string]string{corev1.LabelMetadataName: namespace},
	}}
}

// monitoringPeers returns one peer per monitoring namespace, narrowed to some of its
// pods if the environment says which.
func monitoringPeers(settings instancespec.NetworkPolicySettings) []networkingv1.NetworkPolicyPeer {
	var peers []networkingv1.NetworkPolicyPeer
	for _, namespace := range settings.MonitoringNamespaces {
		peer := namespacePeer(namespace)
		if len(settings.MonitoringPodSelector) > 0 {
			peer.PodSelector = &metav1.LabelSelector{MatchLabels: settings.MonitoringPodSelector}
		}
		peers = append(peers, peer)
	}
	return peers
}

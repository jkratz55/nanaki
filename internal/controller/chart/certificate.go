package chart

import (
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	defaultCertificateDuration    = 365 * 24 * time.Hour
	defaultCertificateRenewBefore = 30 * 24 * time.Hour
	// maxCommonName is the limit of X.509.
	maxCommonName = 64
)

// buildCertificate asks cert-manager for a certificate for the names clients use
// to reach the instance (SPEC §8.10).
func buildCertificate(instance *v1alpha1.RedisInstance, clusterDomain string) (*unstructured.Unstructured, error) {
	tls := instance.Spec.TLS
	service := naming.RedisProxy(instance.Name)
	certificate := &foreignapi.Certificate{
		TypeMeta: metav1.TypeMeta{
			APIVersion: foreignapi.CertificateGVK.GroupVersion().String(),
			Kind:       foreignapi.CertificateGVK.Kind,
		},
		ObjectMeta: metav1.ObjectMeta{Name: naming.Certificate(instance.Name)},
		Spec: foreignapi.CertificateSpec{
			SecretName:     naming.CertificateSecret(instance.Name),
			SecretTemplate: &foreignapi.ObjectMetadata{Labels: objectLabels(instance)},
			DNSNames:       naming.ServiceDNSNames(service, instance.Namespace, clusterDomain),
			Usages:         []string{"server auth"},
			PrivateKey:     &foreignapi.CertificatePrivateKey{Algorithm: "RSA", Size: 2048, RotationPolicy: "Always"},
			Duration:       orDefault(tls.Duration, defaultCertificateDuration),
			RenewBefore:    orDefault(tls.RenewBefore, defaultCertificateRenewBefore),
			IssuerRef: foreignapi.CertificateIssuerReference{
				Group: tls.IssuerRef.Group,
				Kind:  tls.IssuerRef.Kind,
				Name:  tls.IssuerRef.Name,
			},
		},
	}
	// Clients check the DNS names, so a name that is too long can be left out.
	if name := service + "." + instance.Namespace + ".svc"; len(name) <= maxCommonName {
		certificate.Spec.CommonName = name
	}
	return foreignapi.ToUnstructured(certificate)
}

func orDefault(duration *metav1.Duration, standard time.Duration) *metav1.Duration {
	if duration != nil {
		return duration
	}
	return &metav1.Duration{Duration: standard}
}

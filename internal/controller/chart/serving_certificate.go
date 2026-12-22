package chart

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

// ServingCertificate is a certificate cert-manager issued, with its key.
type ServingCertificate struct {
	certificate string
	key         secret.Value
}

// NewServingCertificate reads the Secret cert-manager writes.
func NewServingCertificate(source *corev1.Secret) (*ServingCertificate, error) {
	certificate, key := source.Data[corev1.TLSCertKey], source.Data[corev1.TLSPrivateKeyKey]
	if len(certificate) == 0 || len(key) == 0 {
		return nil, errors.New("the certificate's Secret is incomplete")
	}
	return &ServingCertificate{certificate: string(certificate), key: secret.New(string(key))}, nil
}

// Hash identifies the certificate. It changes with every renewal.
func (c *ServingCertificate) Hash() string {
	hash := sha256.Sum256([]byte(c.certificate))
	return hex.EncodeToString(hash[:])
}

// pem joins certificate and key as HAProxy wants them, in one file. Without a
// line break between the two HAProxy refuses the file.
func (c *ServingCertificate) pem() string {
	separator := ""
	if c.certificate[len(c.certificate)-1] != '\n' {
		separator = "\n"
	}
	return c.certificate + separator + c.key.Reveal()
}

// proxySecret builds the Secret that is mounted into the HAProxy pods.
func (c *ServingCertificate) proxySecret(instance *v1alpha1.RedisInstance) (*unstructured.Unstructured, error) {
	return foreignapi.ToUnstructured(&corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: metav1.ObjectMeta{Name: naming.RedisProxyCertificateSecret(instance.Name)},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{proxyCertificateKey: []byte(c.pem())},
	})
}

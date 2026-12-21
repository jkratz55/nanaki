package foreignapi

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// CertificateGVK identifies cert-manager's Certificate.
var CertificateGVK = schema.GroupVersionKind{Group: "cert-manager.io", Version: "v1", Kind: "Certificate"}

// CertificateConditionReady is the condition that says a certificate was issued
// and is up to date.
const CertificateConditionReady = "Ready"

// Certificate asks cert-manager to keep a signed certificate in a Secret.
type Certificate struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	Spec   CertificateSpec   `json:"spec"`
	Status CertificateStatus `json:"status,omitzero"`
}

// CertificateSpec is the part of the desired state that Nanaki uses.
type CertificateSpec struct {
	SecretName     string                     `json:"secretName"`
	SecretTemplate *ObjectMetadata            `json:"secretTemplate,omitempty"` // copied to the Secret
	CommonName     string                     `json:"commonName,omitempty"`     // at most 64 characters
	DNSNames       []string                   `json:"dnsNames,omitempty"`
	Usages         []string                   `json:"usages,omitempty"`
	PrivateKey     *CertificatePrivateKey     `json:"privateKey,omitempty"`
	Duration       *metav1.Duration           `json:"duration,omitempty"`
	RenewBefore    *metav1.Duration           `json:"renewBefore,omitempty"`
	IssuerRef      CertificateIssuerReference `json:"issuerRef"`
}

// CertificatePrivateKey describes the key cert-manager generates.
type CertificatePrivateKey struct {
	Algorithm      string `json:"algorithm,omitempty"`
	Size           int32  `json:"size,omitempty"`
	RotationPolicy string `json:"rotationPolicy,omitempty"`
}

// CertificateIssuerReference names the issuer that signs the certificate.
type CertificateIssuerReference struct {
	Group string `json:"group,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Name  string `json:"name"`
}

// CertificateStatus is the part of the observed state that Nanaki uses.
type CertificateStatus struct {
	Conditions []CertificateCondition `json:"conditions,omitempty"`
	NotAfter   *metav1.Time           `json:"notAfter,omitempty"`
	// Revision increases with every issuance, which is how renewals are noticed.
	Revision *int `json:"revision,omitempty"`
}

// CertificateCondition is one condition of a Certificate.
type CertificateCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// IsReady reports whether the certificate has been issued, and otherwise why not.
func (c Certificate) IsReady() (ready bool, message string) {
	for _, condition := range c.Status.Conditions {
		if condition.Type == CertificateConditionReady {
			return condition.Status == string(metav1.ConditionTrue), condition.Message
		}
	}
	return false, "cert-manager has not processed the certificate yet"
}

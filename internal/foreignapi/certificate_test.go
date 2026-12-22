package foreignapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCertificate_IsReady(t *testing.T) {
	with := func(conditions ...CertificateCondition) Certificate {
		return Certificate{Status: CertificateStatus{Conditions: conditions}}
	}
	issuing := CertificateCondition{Type: "Issuing", Status: "True", Message: "Issuing certificate"}

	ready, _ := with(issuing, CertificateCondition{Type: "Ready", Status: "True"}).IsReady()
	assert.True(t, ready)

	ready, message := with(CertificateCondition{Type: "Ready", Status: "False", Message: "issuer not found"}).IsReady()
	assert.False(t, ready)
	assert.Equal(t, "issuer not found", message)

	ready, message = with(issuing).IsReady()
	assert.False(t, ready)
	assert.NotEmpty(t, message)
}

func TestCertificate_Failure(t *testing.T) {
	ready := CertificateCondition{Type: "Ready", Status: "True"}
	for want, issuing := range map[string]CertificateCondition{
		"":              {Type: "Issuing", Status: "True", Message: "Renewing certificate"},
		"issuer denied": {Type: "Issuing", Status: "False", Reason: "Denied", Message: "issuer denied"},
	} {
		assert.Equal(t, want, Certificate{Status: CertificateStatus{Conditions: []CertificateCondition{ready, issuing}}}.Failure())
	}
	succeeded := CertificateCondition{Type: "Issuing", Status: "False", Reason: "Issued", Message: "The certificate has been issued"}
	assert.Empty(t, Certificate{Status: CertificateStatus{Conditions: []CertificateCondition{ready, succeeded}}}.Failure())
}

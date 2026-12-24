package chart

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"

	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

func servingCertificate(t *testing.T, certificate, key string) *ServingCertificate {
	t.Helper()
	result, err := NewServingCertificate(&corev1.Secret{Data: map[string][]byte{
		corev1.TLSCertKey: []byte(certificate), corev1.TLSPrivateKeyKey: []byte(key),
	}})
	require.NoError(t, err)
	return result
}

func TestServingCertificate_PEMHasOneLineBreakBetweenTheParts(t *testing.T) {
	assert.Equal(t, "certificate\nkey\n", servingCertificate(t, "certificate", "key\n").pem())
	assert.Equal(t, "certificate\nkey\n", servingCertificate(t, "certificate\n", "key\n").pem())
}

func TestServingCertificate_HashIgnoresTheKey(t *testing.T) {
	hash := servingCertificate(t, "certificate", "key").Hash()
	assert.Len(t, hash, 64)
	assert.Equal(t, hash, servingCertificate(t, "certificate", "other key").Hash())
	assert.NotEqual(t, hash, servingCertificate(t, "renewed", "key").Hash())
}

func TestNewServingCertificate_RefusesAnIncompleteSecret(t *testing.T) {
	_, err := NewServingCertificate(&corev1.Secret{Data: map[string][]byte{corev1.TLSCertKey: []byte("certificate")}})
	assert.ErrorContains(t, err, "incomplete")
}

func TestServingCertificate_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, servingCertificate(t, "certificate", "hunter2"), "hunter2")
	secrettest.AssertHidden(t, *servingCertificate(t, "certificate", "hunter2"), "hunter2")
}

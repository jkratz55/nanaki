package chart

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

func certificateOf(t *testing.T, instance *v1alpha1.RedisInstance) foreignapi.CertificateSpec {
	t.Helper()
	object, err := buildCertificate(instance, "example.internal")
	require.NoError(t, err)
	certificate, err := foreignapi.FromUnstructured[foreignapi.Certificate](object)
	require.NoError(t, err)
	return certificate.Spec
}

func TestBuildCertificate_CoversTheNamesClientsUse(t *testing.T) {
	spec := certificateOf(t, redistest.NewInstance(redistest.WithTLS))
	assert.Equal(t, "orders-cache-haproxy.redis.svc", spec.CommonName)
	assert.Equal(t, []string{
		"orders-cache-haproxy", "orders-cache-haproxy.redis", "orders-cache-haproxy.redis.svc",
		"orders-cache-haproxy.redis.svc.example.internal",
	}, spec.DNSNames)
	assert.Equal(t, 365*24*time.Hour, spec.Duration.Duration)
	assert.Equal(t, 30*24*time.Hour, spec.RenewBefore.Duration)
}

func TestBuildCertificate_UsesTheInstancesDurations(t *testing.T) {
	spec := certificateOf(t, redistest.NewInstance(redistest.WithTLS, func(i *v1alpha1.RedisInstance) {
		i.Spec.TLS.Duration = &metav1.Duration{Duration: 48 * time.Hour}
		i.Spec.TLS.RenewBefore = &metav1.Duration{Duration: time.Hour}
	}))
	assert.Equal(t, 48*time.Hour, spec.Duration.Duration)
	assert.Equal(t, time.Hour, spec.RenewBefore.Duration)
}

// cert-manager refuses a certificate whose common name is over 64 characters.
func TestBuildCertificate_OmitsALongCommonName(t *testing.T) {
	spec := certificateOf(t, redistest.NewInstance(redistest.WithTLS, func(i *v1alpha1.RedisInstance) {
		i.Namespace = strings.Repeat("n", 63)
	}))
	assert.Empty(t, spec.CommonName)
	assert.Len(t, spec.DNSNames, 4)
}

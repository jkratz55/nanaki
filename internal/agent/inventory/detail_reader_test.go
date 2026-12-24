package inventory

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/foreignapi"
)

// fakeReader has at most one Secret and one ConfigMap, and counts how often it is asked.
type fakeReader struct {
	client.Reader
	data  map[string]string
	err   error
	reads int
	name  string // last asked for
}

func (f *fakeReader) Get(_ context.Context, key client.ObjectKey, into client.Object, _ ...client.GetOption) error {
	f.reads++
	f.name = key.String()
	if f.err != nil {
		return f.err
	}
	switch into := into.(type) {
	case *corev1.Secret:
		into.Data = map[string][]byte{}
		for name, value := range f.data {
			into.Data[name] = []byte(value)
		}
	case *corev1.ConfigMap:
		into.Data = f.data
	}
	return nil
}

func newCertificatePEM(t *testing.T, notAfter time.Time) string {
	t.Helper()
	certificate, _ := newCertificateFiles(t, notAfter)
	return string(certificate)
}

func newCertificateFiles(t *testing.T, notAfter time.Time) (certificate, privateKey []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	require.NoError(t, err)
	encodedKey, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encodedKey})
}

func TestDetailReader_Certificate_IsReadOnceForEachIssue(t *testing.T) {
	one, two, three := newCertificatePEM(t, now), newCertificatePEM(t, now), newCertificatePEM(t, now)
	kube := &fakeReader{data: map[string]string{"ca.crt": one, "tls.crt": newCertificatePEM(t, now.Add(time.Hour))}}
	reader, name := newDetailReader(kube, zaptest.NewLogger(t)), types.NamespacedName{Namespace: "redis", Name: "a-tls"}
	issued := &foreignapi.Certificate{ObjectMeta: metav1.ObjectMeta{UID: "u"}}
	found := newObjects()
	found.certificates[name] = issued
	ask := func(at time.Time) certificateDetails {
		details := reader.at(t.Context(), found, at)
		defer details.finish()
		return details.certificate(name)
	}
	assert.Equal(t, certificateDetails{}, ask(now), "not issued yet")
	assert.Zero(t, kube.reads)

	issued.Status.Revision = new(1)
	assert.Equal(t, one, ask(now).caPEM)
	assert.Equal(t, now.Add(time.Hour), ask(now).notAfter.UTC())
	issued.Status.NotAfter = &metav1.Time{Time: now.Add(2 * time.Hour)}
	assert.Equal(t, now.Add(2*time.Hour), ask(now.Add(24*time.Hour)).notAfter.Time, "cert-manager knows better")
	assert.Equal(t, 1, kube.reads)

	issued.Status.Revision, kube.data = new(2), map[string]string{"ca.crt": two}
	assert.Equal(t, two, ask(now).caPEM)
	assert.Equal(t, 2, kube.reads)

	issued.Status.Revision, kube.err = new(3), errors.New("away")
	assert.Equal(t, two, ask(now).caPEM, "better than nothing")
	assert.Equal(t, two, ask(now.Add(detailRetryInterval-1)).caPEM)
	assert.Equal(t, 3, kube.reads)
	kube.err, kube.data = nil, map[string]string{"ca.crt": three}
	assert.Equal(t, three, ask(now.Add(detailRetryInterval)).caPEM)
	assert.Equal(t, three, ask(now.Add(24*time.Hour)).caPEM)
	assert.Equal(t, 4, kube.reads)
}

func TestDetailReader_Certificate_IsReadRegularlyIfNobodyTellsOfChanges(t *testing.T) {
	kube := &fakeReader{data: map[string]string{"tls.crt": newCertificatePEM(t, now)}}
	reader, name := newDetailReader(kube, zaptest.NewLogger(t)), types.NamespacedName{Namespace: "redis", Name: "a-tls"}
	ask := func(at time.Time) certificateDetails {
		details := reader.at(t.Context(), newObjects(), at)
		defer details.finish()
		return details.certificate(name)
	}
	assert.Equal(t, now, ask(now).notAfter.UTC())
	assert.Empty(t, ask(now.Add(unwatchedInterval-1)).caPEM)
	assert.Equal(t, 1, kube.reads)
	kube.data = map[string]string{"tls.crt": "nonsense"}
	assert.Nil(t, ask(now.Add(unwatchedInterval)).notAfter)
	kube.data = map[string]string{"tls.crt": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("x")}))}
	assert.Nil(t, ask(now.Add(2*unwatchedInterval)).notAfter)
	assert.Equal(t, 3, kube.reads)

	reader.at(t.Context(), newObjects(), now).finish()
	assert.Empty(t, reader.certificates, "the instance is gone")
}

func TestCertificatesIn(t *testing.T) {
	first, second := newCertificatePEM(t, now), newCertificatePEM(t, now)
	assert.Equal(t, first+second, certificatesIn([]byte("# Caf\xe9\n"+first+"\xff\n"+second)))
	for name, data := range map[string]string{
		"nothing":     "",
		"binary":      "\x30\x82\xff",
		"a key":       string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("secret")})),
		"a wrong one": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("x")})),
	} {
		assert.Empty(t, certificatesIn([]byte(data)), name)
	}
}

func TestDetailReader_MasterGroup(t *testing.T) {
	for want, data := range map[string]map[string]string{
		"from-script": {"init.sh": "set -eu\n    MASTER_GROUP=\"from-script\"\n", "sentinel.conf": "sentinel monitor x 1 2 3"},
		"from-conf":   {"init.sh": "echo", "sentinel.conf": "dir /data\nsentinel monitor from-conf 10.0.0.1 6379 2\n"},
		"mymaster":    {"init.sh": `echo MASTER_GROUP="other"`},
	} {
		kube := &fakeReader{data: data}
		reader := newDetailReader(kube, zaptest.NewLogger(t))
		found, release := newObjects(), types.NamespacedName{Namespace: "legacy", Name: "a"}
		statefulSet := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{UID: "u", Generation: 1}}
		found.statefulSets[types.NamespacedName{Namespace: "legacy", Name: "a-server"}] = statefulSet
		ask := func(at time.Time) string {
			details := reader.at(t.Context(), found, at)
			defer details.finish()
			return details.masterGroup(release)
		}
		assert.Equal(t, want, ask(now))
		assert.Equal(t, want, ask(now.Add(24*time.Hour)))
		assert.Equal(t, "legacy/a-configmap", kube.name)
		assert.Equal(t, 1, kube.reads)
		statefulSet.Generation, kube.err = 2, errors.New("away")
		assert.Equal(t, "mymaster", ask(now))
		kube.err = nil
		assert.Equal(t, "mymaster", ask(now))
		assert.Equal(t, 2, kube.reads)
		assert.Equal(t, want, ask(now.Add(detailRetryInterval)))
		assert.Equal(t, 3, kube.reads)
	}
}

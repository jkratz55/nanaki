package tlssecret

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

const namespace = "dragonfly"

type fixture struct {
	kube    client.Client
	clock   *clock.Fake
	janitor *Janitor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, apiextensionsv1.AddToScheme(scheme))
	kube := kubetest.Start(t, scheme, "test/fixtures/crds")
	require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}))
	now := clock.NewFake(time.Date(2026, 12, 21, 15, 4, 5, 0, time.UTC))
	return &fixture{kube: kube, clock: now, janitor: NewJanitor(kube, kube, now, zaptest.NewLogger(t))}
}

// issue creates the Secret cert-manager would write for an instance.
func (f *fixture) issue(t *testing.T, instance string, changes ...func(*corev1.Secret)) {
	t.Helper()
	issued := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace, Name: naming.CertificateSecret(instance),
			Labels:      naming.ObjectLabels(instance, "dragonfly"),
			Annotations: map[string]string{annotationCertificateName: naming.Certificate(instance)},
		},
		Type: corev1.SecretTypeTLS,
		Data: map[string][]byte{corev1.TLSCertKey: []byte("certificate"), corev1.TLSPrivateKeyKey: []byte("key")},
	}
	for _, change := range changes {
		change(issued)
	}
	require.NoError(t, f.kube.Create(t.Context(), issued))
}

func (f *fixture) createCertificate(t *testing.T, instance string) *unstructured.Unstructured {
	t.Helper()
	certificate := foreignapi.NewCertificate()
	certificate.SetNamespace(namespace)
	certificate.SetName(naming.Certificate(instance))
	certificate.Object["spec"] = map[string]any{
		"secretName": naming.CertificateSecret(instance), "dnsNames": []any{instance}, "issuerRef": map[string]any{"name": "internal-ca"},
	}
	require.NoError(t, f.kube.Create(t.Context(), certificate))
	return certificate
}

func (f *fixture) reconcile(t *testing.T, instance string) time.Duration {
	t.Helper()
	result, err := f.janitor.Reconcile(t.Context(), request(instance))
	require.NoError(t, err)
	return result.RequeueAfter
}

func request(instance string) reconcile.Request {
	return reconcile.Request{NamespacedName: client.ObjectKey{Namespace: namespace, Name: naming.CertificateSecret(instance)}}
}

func (f *fixture) hasSecret(t *testing.T, instance string) bool {
	t.Helper()
	err := f.kube.Get(t.Context(), request(instance).NamespacedName, &corev1.Secret{})
	require.NoError(t, client.IgnoreNotFound(err))
	return !apierrors.IsNotFound(err)
}

func TestJanitor_Reconcile(t *testing.T) {
	f := newFixture(t)
	t.Run("deletes after the grace period", func(t *testing.T) { testDeletes(t, f) })
	t.Run("starts over when the certificate returns", func(t *testing.T) { testCertificateReturns(t, f) })
	t.Run("keeps other secrets", func(t *testing.T) { testKeepsOthers(t, f) })
	t.Run("keeps mounted secrets", func(t *testing.T) { testKeepsMounted(t, f) })
	t.Run("keeps everything without cert-manager", func(t *testing.T) { testCertManagerGone(t, f) }) // must be last
}

func testDeletes(t *testing.T, f *fixture) {
	f.issue(t, "gone")
	assert.Equal(t, gracePeriod, f.reconcile(t, "gone"))
	f.clock.Advance(gracePeriod - time.Second)
	assert.Equal(t, time.Second, f.reconcile(t, "gone"))
	assert.True(t, f.hasSecret(t, "gone"))
	f.clock.Advance(time.Second)
	assert.Zero(t, f.reconcile(t, "gone"))
	assert.False(t, f.hasSecret(t, "gone"))

	// Another Secret of the same name has a grace period of its own.
	f.issue(t, "gone")
	assert.Equal(t, gracePeriod, f.reconcile(t, "gone"))
}

func testCertificateReturns(t *testing.T, f *fixture) {
	f.issue(t, "returns")
	f.reconcile(t, "returns")
	f.clock.Advance(gracePeriod)
	certificate := f.createCertificate(t, "returns")
	assert.Zero(t, f.reconcile(t, "returns"))
	require.NoError(t, f.kube.Delete(t.Context(), certificate))
	assert.Equal(t, gracePeriod, f.reconcile(t, "returns"))
	assert.True(t, f.hasSecret(t, "returns"))
}

func testKeepsOthers(t *testing.T, f *fixture) {
	for name, change := range map[string]func(*corev1.Secret){
		"owned": func(s *corev1.Secret) {
			s.OwnerReferences = []metav1.OwnerReference{{APIVersion: "cert-manager.io/v1", Kind: "Certificate", Name: "owned-tls", UID: "1"}}
		},
		"foreign":     func(s *corev1.Secret) { delete(s.Labels, naming.LabelManagedBy) },
		"handwritten": func(s *corev1.Secret) { s.Annotations = nil },
		"opaque":      func(s *corev1.Secret) { s.Type = corev1.SecretTypeOpaque },
	} {
		f.issue(t, name, change)
		assert.Zero(t, f.reconcile(t, name), name)
		f.clock.Advance(gracePeriod)
		assert.Zero(t, f.reconcile(t, name), name)
		assert.True(t, f.hasSecret(t, name), name)
	}
}

func testKeepsMounted(t *testing.T, f *fixture) {
	f.issue(t, "mounted")
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "mounted-0", Labels: naming.ObjectLabels("mounted", "dragonfly")},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "dragonfly", Image: "dragonfly"}},
			Volumes: []corev1.Volume{{Name: "tls", VolumeSource: corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{SecretName: naming.CertificateSecret("mounted")},
			}}},
		},
	}
	require.NoError(t, f.kube.Create(t.Context(), pod))
	f.reconcile(t, "mounted")
	f.clock.Advance(gracePeriod)
	assert.Equal(t, gracePeriod, f.reconcile(t, "mounted"))
	assert.True(t, f.hasSecret(t, "mounted"))
	require.NoError(t, f.kube.Delete(t.Context(), pod, client.GracePeriodSeconds(0)))
	f.reconcile(t, "mounted")
	assert.False(t, f.hasSecret(t, "mounted"))
}

// Uninstalling cert-manager deletes every Certificate. That must not take the keys
// of running instances along.
func testCertManagerGone(t *testing.T, f *fixture) {
	f.issue(t, "survives")
	f.reconcile(t, "survives")
	f.clock.Advance(gracePeriod)
	definition := &apiextensionsv1.CustomResourceDefinition{ObjectMeta: metav1.ObjectMeta{Name: "certificates.cert-manager.io"}}
	require.NoError(t, f.kube.Delete(t.Context(), definition))
	require.Eventually(t, func() bool {
		return apierrors.IsNotFound(f.kube.Get(t.Context(), client.ObjectKeyFromObject(definition), definition))
	}, 10*time.Second, 50*time.Millisecond)
	require.Eventually(t, func() bool {
		_, err := f.janitor.Reconcile(t.Context(), request("survives"))
		return err != nil || !f.hasSecret(t, "survives")
	}, 10*time.Second, 50*time.Millisecond)
	assert.True(t, f.hasSecret(t, "survives"))
}

func TestSecretOfCertificate(t *testing.T) {
	certificate := foreignapi.NewCertificate()
	certificate.SetNamespace(namespace)
	assert.Empty(t, secretOfCertificate(t.Context(), certificate))
	certificate.Object["spec"] = map[string]any{"secretName": "sessions-tls"}
	assert.Equal(t, []reconcile.Request{request("sessions")}, secretOfCertificate(t.Context(), certificate))
}

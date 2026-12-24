package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

// reloadTest is a certificateReloader for the instance redis/a with two pods.
type reloadTest struct {
	*certificateReloader
	cluster  *fakeCluster
	kube     client.WithWatch
	resource *foreignapi.Dragonfly
	issued   *foreignapi.Certificate
	logs     *observer.ObservedLogs
	wake     chan struct{}
	reloaded []string // addresses
	stale    bool     // whether the pod a-1 presents another certificate
	err      error    // of the pod a-1
}

func newReloadTest(t *testing.T) *reloadTest {
	t.Helper()
	stored := foreignapi.Dragonfly{ObjectMeta: metav1.ObjectMeta{
		Namespace: "redis", Name: "a", UID: "u", Labels: map[string]string{naming.LabelInstance: "a"},
	}}
	stored.Spec.TLSSecretRef = &corev1.SecretReference{Name: "a-tls"}
	object := &unstructured.Unstructured{}
	object.SetGroupVersionKind(foreignapi.DragonflyGVK)
	object.SetNamespace("redis")
	object.SetName("a")
	object.SetUID("u")
	core, logs := observer.New(zap.DebugLevel)
	r := &reloadTest{
		cluster: &fakeCluster{objects: newObjects()}, resource: &stored, logs: logs, wake: make(chan struct{}, 1),
		kube: fake.NewClientBuilder().WithScheme(NewScheme()).WithObjects(object, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "a-tls"}, Data: map[string][]byte{"tls.crt": fileOf("first")},
		}).Build(),
		issued: &foreignapi.Certificate{ObjectMeta: metav1.ObjectMeta{UID: "c"}, Status: foreignapi.CertificateStatus{Revision: new(1)}},
	}
	labels := map[string]string{"app": "a", "app.kubernetes.io/name": "dragonfly"}
	leaving := newPod("a-9", "10.0.0.9", labels)
	leaving.DeletionTimestamp = &metav1.Time{Time: now}
	r.cluster.objects.pods["redis"] = []*corev1.Pod{
		newPod("a-0", "10.0.0.1", labels), newPod("a-1", "10.0.0.2", labels), newPod("a-2", "", labels), leaving,
		newPod("b-0", "10.0.0.3", map[string]string{"app": "b", "app.kubernetes.io/name": "dragonfly"}),
	}
	r.cluster.objects.dragonflies = []*foreignapi.Dragonfly{r.resource}
	r.cluster.objects.certificates[types.NamespacedName{Namespace: "redis", Name: "a-tls"}] = r.issued
	r.certificateReloader = newCertificateReloader(r.cluster, r.kube, r.wake, zap.New(core))
	r.reload = func(_ context.Context, address string) error {
		r.reloaded = append(r.reloaded, address)
		if address == "10.0.0.2:9999" {
			return r.err
		}
		return nil
	}
	r.present = func(ctx context.Context, address string) ([]byte, error) {
		if address == "10.0.0.2:6379" && r.stale {
			return []byte("an old one"), nil
		}
		_, certificate, err := r.readCertificate(ctx, types.NamespacedName{Namespace: "redis", Name: "a-tls"})
		return certificate, err
	}
	return r
}

// fileOf returns a file that looks like one with a certificate.
func fileOf(certificate string) []byte {
	if certificate == "" {
		return nil
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte(certificate)})
}

// renew stores another certificate, as cert-manager does.
func (r *reloadTest) renew(t *testing.T, certificate string) {
	t.Helper()
	found := &corev1.Secret{}
	require.NoError(t, r.kube.Get(t.Context(), client.ObjectKey{Namespace: "redis", Name: "a-tls"}, found))
	found.Data = map[string][]byte{"tls.crt": fileOf(certificate)}
	require.NoError(t, r.kube.Update(t.Context(), found))
	r.issued.Status.Revision = new(*r.issued.Status.Revision + 1)
}

// marker returns the annotation, which the cache learns of too.
func (r *reloadTest) marker(t *testing.T) string {
	t.Helper()
	object := &unstructured.Unstructured{}
	object.SetGroupVersionKind(foreignapi.DragonflyGVK)
	require.NoError(t, r.kube.Get(t.Context(), client.ObjectKey{Namespace: "redis", Name: "a"}, object))
	r.resource.Annotations = object.GetAnnotations()
	return object.GetAnnotations()["nanaki.jkratz55.github.io/tls-reloaded-hash"]
}

func (r *reloadTest) takeReloaded() []string {
	defer func() { r.reloaded = nil }()
	return r.reloaded
}

func hashOf(certificate string) string {
	hash := sha256.Sum256(fileOf(certificate))
	return hex.EncodeToString(hash[:])
}

func TestCertificateReloader_Check(t *testing.T) {
	r, all := newReloadTest(t), []string{"10.0.0.1:9999", "10.0.0.2:9999"}
	// Nobody knows which certificate the pods use.
	assert.Equal(t, now.Add(projectionTime), r.check(t.Context(), now))
	r.check(t.Context(), now.Add(projectionTime-1))
	assert.Empty(t, r.takeReloaded(), "the pods may not have the files yet")
	at := now.Add(projectionTime)
	assert.Equal(t, at.Add(certificateInterval), r.check(t.Context(), at))
	assert.Equal(t, all, r.takeReloaded())
	assert.Equal(t, hashOf("first"), r.marker(t))

	at = at.Add(certificateInterval)
	assert.Equal(t, at.Add(certificateInterval), r.check(t.Context(), at), "there is nothing to wait for")
	assert.Empty(t, r.takeReloaded())

	// A renewal is noticed at once, and again if there is another one meanwhile.
	r.renew(t, "second")
	at = at.Add(time.Second)
	assert.Equal(t, at.Add(projectionTime), r.check(t.Context(), at))
	r.renew(t, "third")
	at = at.Add(time.Minute)
	assert.Equal(t, at.Add(projectionTime), r.check(t.Context(), at))
	r.err = errors.New("loading")
	at = at.Add(projectionTime)
	assert.Equal(t, at.Add(certificateInterval), r.check(t.Context(), at))
	assert.Equal(t, all, r.takeReloaded())
	assert.Equal(t, hashOf("first"), r.marker(t), "not every pod uses it")
	warnings := r.logs.FilterLevelExact(zap.WarnLevel).All()
	require.Len(t, warnings, 1)
	assert.Equal(t, "pod a-1: loading", warnings[0].ContextMap()["error"])

	r.err = nil
	r.check(t.Context(), at.Add(time.Second))
	assert.Empty(t, r.takeReloaded())
	r.check(t.Context(), at.Add(certificateInterval))
	assert.Equal(t, all, r.takeReloaded())
	assert.Equal(t, hashOf("third"), r.marker(t))
}

// The kubelet may take longer than expected to replace the files. The server then reads the old
// ones again, and says that all is well.
func TestCertificateReloader_Check_BelievesOnlyWhatTheServerPresents(t *testing.T) {
	r := newReloadTest(t)
	r.stale = true
	r.check(t.Context(), now)
	at := now.Add(projectionTime)
	r.check(t.Context(), at)
	assert.Empty(t, r.marker(t))
	warnings := r.logs.FilterLevelExact(zap.WarnLevel).All()
	require.Len(t, warnings, 1)
	assert.Equal(t, "pod a-1: it still presents another certificate", warnings[0].ContextMap()["error"])
	r.stale = false
	r.check(t.Context(), at.Add(certificateInterval))
	assert.Equal(t, hashOf("first"), r.marker(t))
}

func TestPresentedCertificate(t *testing.T) {
	first, firstKey := newCertificateFiles(t, time.Now().Add(time.Hour))
	second, secondKey := newCertificateFiles(t, time.Now().Add(2*time.Hour))
	server := enginetest.StartTLSDragonfly(t, "password", first, firstKey)
	presented := func() string {
		certificate, err := presentedCertificate(t.Context(), server.ClientAddress)
		require.NoError(t, err)
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate}))
	}
	assert.Equal(t, string(first), presented())
	server.Renew(t, second, secondKey)
	assert.Equal(t, string(first), presented(), "it does not notice")
	require.NoError(t, reloadCertificate(t.Context(), server.AdminAddress))
	assert.Equal(t, string(second), presented())
	_, err := presentedCertificate(t.Context(), "127.0.0.1:1")
	assert.ErrorContains(t, err, "ask for the certificate")
}

func TestCertificateReloader_Check_WithoutCertManager(t *testing.T) {
	r := newReloadTest(t)
	clear(r.cluster.objects.certificates)
	r.check(t.Context(), now)
	r.check(t.Context(), now.Add(projectionTime))
	require.Equal(t, hashOf("first"), r.marker(t))
	r.takeReloaded()

	r.renew(t, "second")
	at := now.Add(projectionTime + certificateInterval)
	r.check(t.Context(), at.Add(-1))
	assert.Empty(t, r.known[types.NamespacedName{Namespace: "redis", Name: "a"}].pending)
	assert.Equal(t, at.Add(projectionTime), r.check(t.Context(), at))
	r.check(t.Context(), at.Add(projectionTime))
	assert.Len(t, r.takeReloaded(), 2)
	assert.Equal(t, hashOf("second"), r.marker(t))
}

func TestCertificateReloader_Check_OnlyManagedInstancesWithTLS(t *testing.T) {
	for name, change := range map[string]func(*foreignapi.Dragonfly){
		"without TLS": func(d *foreignapi.Dragonfly) { d.Spec.TLSSecretRef = nil },
		"unmanaged":   func(d *foreignapi.Dragonfly) { d.Labels = nil },
		"deleted":     func(d *foreignapi.Dragonfly) { d.DeletionTimestamp = &metav1.Time{Time: now} },
	} {
		r := newReloadTest(t)
		change(r.resource)
		assert.Equal(t, now.Add(certificateInterval), r.check(t.Context(), now), name)
		r.check(t.Context(), now.Add(certificateInterval))
		assert.Empty(t, r.reloaded, name)
		assert.Empty(t, r.known, name)
	}
}

func TestCertificateReloader_Check_SurvivesTrouble(t *testing.T) {
	r := newReloadTest(t)
	r.cluster.err = errors.New("no cache")
	assert.Equal(t, now.Add(certificateInterval), r.check(t.Context(), now))
	r.cluster.err = nil
	r.renew(t, "")
	assert.Equal(t, now.Add(certificateInterval), r.check(t.Context(), now), "there is no certificate in the Secret")
	assert.Equal(t, 1, r.logs.FilterMessage("cannot read the certificate of an instance").Len())
	r.renew(t, "second")
	r.check(t.Context(), now)
	r.resource.UID = "later"
	r.kubernetes = interceptor.NewClient(r.kube, interceptor.Funcs{
		Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
			return errors.New("away")
		},
	})
	r.check(t.Context(), now.Add(time.Minute))
	r.check(t.Context(), now.Add(time.Minute+projectionTime-1))
	assert.Empty(t, r.takeReloaded(), "it is another instance, so the waiting begins again")
	r.check(t.Context(), now.Add(time.Minute+projectionTime))
	assert.Len(t, r.takeReloaded(), 2)
	assert.Empty(t, r.marker(t))
	assert.Equal(t, 1, r.logs.FilterMessage("cannot record that the renewed certificate is in use").Len())

	r.cluster.objects.dragonflies = nil
	r.check(t.Context(), now)
	assert.Empty(t, r.known)
}

func TestCertificateReloader_Mark(t *testing.T) {
	kube := kubetest.Start(t, NewScheme(), "test/fixtures/crds")
	require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "redis"}}))
	stored := newBareDragonfly(t, "a")
	require.NoError(t, kube.Create(t.Context(), stored))
	r := newCertificateReloader(nil, kube, nil, zap.NewNop())
	seen := &foreignapi.Dragonfly{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "a", UID: "earlier"}}
	assert.True(t, apierrors.IsInvalid(r.mark(t.Context(), seen, "x")), "it is another instance by now")
	seen.UID = stored.GetUID()
	require.NoError(t, r.mark(t.Context(), seen, "y"))
	require.NoError(t, kube.Get(t.Context(), client.ObjectKeyFromObject(stored), stored))
	assert.Equal(t, map[string]string{naming.AnnotationTLSReloadedHash: "y"}, stored.GetAnnotations())
	assert.EqualValues(t, 1, stored.GetGeneration(), "nothing for the operator to do")
}

func TestCertificateReloader_Run(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newReloadTest(t)
		ctx, stop := context.WithCancel(t.Context())
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			r.run(ctx)
		}()
		time.Sleep(projectionTime)
		synctest.Wait()
		assert.Equal(t, hashOf("first"), r.marker(t))
		r.renew(t, "second")
		r.wake <- struct{}{}
		synctest.Wait()
		time.Sleep(projectionTime)
		synctest.Wait()
		assert.Equal(t, hashOf("second"), r.marker(t))
		stop()
		<-stopped
	})
}

func TestReloadCertificate(t *testing.T) {
	_, admin := enginetest.StartDragonfly(t, "password")
	assert.ErrorContains(t, reloadCertificate(t.Context(), admin), "CONFIG SET tls", "it was started without TLS")
	assert.ErrorContains(t, reloadCertificate(t.Context(), "127.0.0.1:1"), "connect")
}

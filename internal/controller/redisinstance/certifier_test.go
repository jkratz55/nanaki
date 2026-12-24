package redisinstance

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

func condition(name, status, message string) map[string]any {
	return map[string]any{"type": name, "status": status, "reason": "Test", "message": message}
}

func TestCertifier(t *testing.T) {
	f := newFixture(t)
	t.Run("waits for the certificate", func(t *testing.T) { testWaitsForCertificate(t, f) })
	t.Run("renews", func(t *testing.T) { testRenews(t, f) })
	t.Run("removes everything when TLS is turned off", func(t *testing.T) { testTurnsOff(t, f) })
	t.Run("gives up a certificate that was never issued", func(t *testing.T) { testTurnsOffWhileWaiting(t, f) })
	t.Run("deletes the keys with the instance", func(t *testing.T) { testDeletesKeys(t, f) })
	t.Run("goes on while cert-manager cannot be reached", func(t *testing.T) { testWebhookDown(t, f) })
	t.Run("needs cert-manager", func(t *testing.T) { testNeedsCertManager(t, f) }) // must be last
}

func testWaitsForCertificate(t *testing.T, f *fixture) {
	f.create(t, "encrypted", redistest.WithTLS)
	f.reconcile(t, "encrypted")
	_, err := f.credential.Reconcile(t.Context(), request("encrypted"))
	require.NoError(t, err)
	instance, _ := f.reconcile(t, "encrypted")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonWaitingForCertificate)
	assertCondition(t, instance, v1alpha1.ConditionCertificateReady, metav1.ConditionFalse, "Issuing")
	assert.False(t, f.exists(t, &appsv1.Deployment{}, "encrypted-haproxy"), "it would serve plain text")

	f.issue(t, "encrypted", "", condition("Ready", "False", ""), condition("Issuing", "False", "the issuer said no"))
	instance, _ = f.reconcile(t, "encrypted")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonWaitingForCertificate)
	assertCondition(t, instance, v1alpha1.ConditionCertificateReady, metav1.ConditionFalse, "Failed")

	f.issue(t, "encrypted", "", condition("Ready", "True", ""))
	instance, _ = f.reconcile(t, "encrypted")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonWaitingForCertificate)

	f.issue(t, "encrypted", "first", condition("Ready", "True", ""))
	instance, _ = f.reconcile(t, "encrypted")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionTrue, "Applied")
	assertCondition(t, instance, v1alpha1.ConditionCertificateReady, metav1.ConditionTrue, "Issued")
	assert.True(t, instance.Status.Endpoints.TLS)
	derived := &corev1.Secret{}
	require.True(t, f.exists(t, derived, "encrypted-proxy-tls"))
	assert.Equal(t, "first\nkey of first", string(derived.Data["tls.pem"]))
	assert.NotEmpty(t, certificateHash(t, f))
}

// certificateHash returns what the HAProxy pods of the instance "encrypted" carry.
func certificateHash(t *testing.T, f *fixture) string {
	t.Helper()
	proxy := &appsv1.Deployment{}
	require.True(t, f.exists(t, proxy, "encrypted-haproxy"))
	return proxy.Spec.Template.Annotations[naming.AnnotationTLSCertHash]
}

func statefulSetGeneration(t *testing.T, f *fixture) int64 {
	t.Helper()
	statefulSet := &appsv1.StatefulSet{}
	require.True(t, f.exists(t, statefulSet, "encrypted-server"))
	return statefulSet.Generation
}

func testRenews(t *testing.T, f *fixture) {
	hash, generation := certificateHash(t, f), statefulSetGeneration(t, f)
	f.issue(t, "encrypted", "second", condition("Ready", "True", ""))
	f.reconcile(t, "encrypted")
	renewed := certificateHash(t, f)
	assert.NotEqual(t, hash, renewed)

	// The certificate has expired, but other changes must still go through.
	f.issue(t, "encrypted", "", condition("Ready", "False", "expired"), condition("Issuing", "False", "the issuer is gone"))
	instance, _ := f.reconcile(t, "encrypted")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionTrue, "Applied")
	assertCondition(t, instance, v1alpha1.ConditionCertificateReady, metav1.ConditionFalse, "Failed")
	assertCondition(t, instance, v1alpha1.ConditionReady, metav1.ConditionFalse, "Failed")
	assert.Equal(t, renewed, certificateHash(t, f))
	assert.Equal(t, generation, statefulSetGeneration(t, f), "Redis has nothing to do with it")
}

func testTurnsOff(t *testing.T, f *fixture) {
	generation := statefulSetGeneration(t, f)
	instance := &v1alpha1.RedisInstance{}
	require.True(t, f.exists(t, instance, "encrypted"))
	instance.Spec.TLS = nil
	require.NoError(t, f.kube.Update(t.Context(), instance))
	instance, _ = f.reconcile(t, "encrypted")
	assertCondition(t, instance, v1alpha1.ConditionCertificateReady, metav1.ConditionTrue, "NotRequired")
	f.assertNoCertificate(t, "encrypted")
	assert.Empty(t, certificateHash(t, f))
	assert.Equal(t, generation, statefulSetGeneration(t, f))
}

func testTurnsOffWhileWaiting(t *testing.T, f *fixture) {
	f.create(t, "undecided", redistest.WithTLS)
	f.reconcile(t, "undecided")
	_, err := f.credential.Reconcile(t.Context(), request("undecided"))
	require.NoError(t, err)
	instance, _ := f.reconcile(t, "undecided")
	require.True(t, f.exists(t, foreignapi.NewCertificate(), "undecided-tls"))
	assert.Empty(t, instance.Status.Inventory)
	instance.Spec.TLS = nil
	require.NoError(t, f.kube.Update(t.Context(), instance))
	instance, _ = f.reconcile(t, "undecided")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionTrue, "Applied")
	f.assertNoCertificate(t, "undecided")
}

func testDeletesKeys(t *testing.T, f *fixture) {
	f.create(t, "deleted", redistest.WithTLS)
	f.reconcile(t, "deleted")
	_, err := f.credential.Reconcile(t.Context(), request("deleted"))
	require.NoError(t, err)
	f.reconcile(t, "deleted")
	f.issue(t, "deleted", "certificate", condition("Ready", "True", ""))
	instance, _ := f.reconcile(t, "deleted")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionTrue, "Applied")
	require.NoError(t, f.kube.Delete(t.Context(), instance))
	f.reconcile(t, "deleted")
	f.reconcile(t, "deleted")
	assert.False(t, f.exists(t, &v1alpha1.RedisInstance{}, "deleted"))
	f.assertNoCertificate(t, "deleted")
}

// If cert-manager's webhook does not answer, the API server refuses every change of a
// Certificate, also one that changes nothing.
func testWebhookDown(t *testing.T, f *fixture) {
	const name = "webhook-down"
	f.create(t, name, redistest.WithTLS)
	f.reconcile(t, name)
	_, err := f.credential.Reconcile(t.Context(), request(name))
	require.NoError(t, err)
	f.reconcile(t, name)
	f.issue(t, name, "first", condition("Ready", "True", ""))
	instance, _ := f.reconcile(t, name)
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionTrue, "Applied")
	f.drainEvents()

	fail, none := admissionv1.Fail, admissionv1.SideEffectClassNone
	webhook := &admissionv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: "cert-manager-webhook"},
		Webhooks: []admissionv1.ValidatingWebhook{{
			Name: "webhook.cert-manager.io", FailurePolicy: &fail, SideEffects: &none, AdmissionReviewVersions: []string{"v1"},
			ClientConfig: admissionv1.WebhookClientConfig{URL: new("https://127.0.0.1:1/validate")},
			Rules: []admissionv1.RuleWithOperations{{
				Operations: []admissionv1.OperationType{admissionv1.Create, admissionv1.Update},
				Rule:       admissionv1.Rule{APIGroups: []string{"cert-manager.io"}, APIVersions: []string{"v1"}, Resources: []string{"*/*"}},
			}},
		}},
	}
	require.NoError(t, f.kube.Create(t.Context(), webhook))
	defer func() { require.NoError(t, f.kube.Delete(t.Context(), webhook)) }()
	require.Eventually(t, func() bool { // The API server needs a moment to know it.
		certificate := foreignapi.NewCertificate()
		require.True(t, f.exists(t, certificate, naming.Certificate(name)))
		certificate.SetAnnotations(map[string]string{"example.com/try": "x"})
		return f.kube.Update(t.Context(), certificate, client.DryRunAll) != nil
	}, 30*time.Second, 100*time.Millisecond)

	metav1.SetMetaDataAnnotation(&instance.ObjectMeta, naming.AnnotationRestartRequestedAt, "2026-12-21T15:30:00Z")
	require.NoError(t, f.kube.Update(t.Context(), instance))
	for range 2 {
		instance, _ = f.reconcile(t, name)
		reconciled := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReconciled)
		assert.Equal(t, metav1.ConditionTrue, reconciled.Status)
		assert.Contains(t, reconciled.Message, "the Certificate could not be updated: ")
		// It may be the issuer that is not the one that the spec asks for.
		assertCondition(t, instance, v1alpha1.ConditionCertificateReady, metav1.ConditionFalse, "NotApplied")
		assertCondition(t, instance, v1alpha1.ConditionReady, metav1.ConditionFalse, "NotApplied")
	}
	events := f.drainEvents()
	require.Len(t, events, 1, "reported once")
	assert.Contains(t, events[0], "CertificateNotApplied")
	statefulSet := &appsv1.StatefulSet{}
	require.True(t, f.exists(t, statefulSet, naming.RedisStatefulSet(name)))
	assert.Equal(t, "2026-12-21T15:30:00Z", statefulSet.Spec.Template.Annotations[naming.AnnotationRestartedAt])
	assert.True(t, f.exists(t, foreignapi.NewCertificate(), naming.Certificate(name)), "it is not pruned either")
	assert.Contains(t, instance.Status.Inventory, v1alpha1.InventoryEntry{
		Group: foreignapi.CertificateGVK.Group, Kind: foreignapi.CertificateGVK.Kind, Name: naming.Certificate(name),
	})
}

func testNeedsCertManager(t *testing.T, f *fixture) {
	f.reconciler.certifier.hasCertManager, f.reconciler.observer.hasCertManager = false, false
	f.create(t, "alone", redistest.WithTLS)
	f.reconcile(t, "alone")
	_, err := f.credential.Reconcile(t.Context(), request("alone"))
	require.NoError(t, err)
	f.drainEvents()
	instance, _ := f.reconcile(t, "alone")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonWaitingForCertificate)
	assertCondition(t, instance, v1alpha1.ConditionCertificateReady, metav1.ConditionFalse, "CertManagerNotInstalled")
	assert.Equal(t, []string{reasonWaitingForCertificate}, f.drainEvents())
	assert.False(t, f.exists(t, &appsv1.Deployment{}, "alone-haproxy"))
}

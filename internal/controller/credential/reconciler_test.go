package credential

import (
	"fmt"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

// fixture runs the reconciler against a real API server, one credential per test.
type fixture struct {
	kube       client.Client
	reconciler *Reconciler
	servers    *fakeServers
	store      *fakeStore
	clock      *clock.Fake
	events     chan string
	logs       *observer.ObservedLogs
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, v1alpha1.AddToScheme(scheme))
	kube := kubetest.Start(t, scheme, "api/crds", "test/fixtures/crds")
	recorder := events.NewFakeRecorder(100)
	core, logs := observer.New(zap.DebugLevel)
	settings := config.Default()
	settings.ClusterName = "test"
	f := &fixture{
		kube: kube, servers: &fakeServers{}, store: newFakeStore(), clock: clock.NewFake(time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)),
		events: recorder.Events, logs: logs,
	}
	f.reconciler = newReconciler(Dependencies{
		Client: kube, Live: kube, Store: f.store, Config: settings, Recorder: recorder, Clock: f.clock, Metrics: prometheus.NewRegistry(), Logger: zap.New(core),
	}, f.servers)
	return f
}

func (f *fixture) create(t *testing.T, name string, changes ...func(*v1alpha1.InstanceCredential)) {
	t.Helper()
	credential := &v1alpha1.InstanceCredential{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name},
		Spec:       v1alpha1.InstanceCredentialSpec{Engine: "redis", InstanceName: name},
	}
	for _, change := range changes {
		change(credential)
	}
	require.NoError(t, f.kube.Create(t.Context(), credential))
}

func (f *fixture) reconcile(t *testing.T, name string) *v1alpha1.InstanceCredential {
	t.Helper()
	key := client.ObjectKey{Namespace: "default", Name: name}
	result, err := f.reconciler.Reconcile(t.Context(), ctrl.Request{NamespacedName: key})
	require.NoError(t, err)
	assert.Positive(t, result.RequeueAfter)
	credential := &v1alpha1.InstanceCredential{}
	require.NoError(t, f.kube.Get(t.Context(), key, credential))
	return credential
}

// change edits the spec of a credential and reconciles it.
func (f *fixture) change(t *testing.T, name string, edit func(*v1alpha1.InstanceCredential)) *v1alpha1.InstanceCredential {
	t.Helper()
	credential := &v1alpha1.InstanceCredential{}
	require.NoError(t, f.kube.Get(t.Context(), client.ObjectKey{Namespace: "default", Name: name}, credential))
	edit(credential)
	require.NoError(t, f.kube.Update(t.Context(), credential))
	return f.reconcile(t, name)
}

// remove deletes a credential and reconciles it once. It returns when the reconciler
// wants to try again, and whether the credential is gone.
func (f *fixture) remove(t *testing.T, name string) (retryAfter time.Duration, isGone bool) {
	t.Helper()
	credential := &v1alpha1.InstanceCredential{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name}}
	require.NoError(t, client.IgnoreNotFound(f.kube.Delete(t.Context(), credential)))
	result, err := f.reconciler.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(credential)})
	require.NoError(t, err)
	return result.RequeueAfter, apierrors.IsNotFound(f.kube.Get(t.Context(), client.ObjectKeyFromObject(credential), credential))
}

func (f *fixture) secret(t *testing.T, name string) *corev1.Secret {
	t.Helper()
	result := &corev1.Secret{}
	key := client.ObjectKey{Namespace: "default", Name: naming.CredentialsSecret(name)}
	require.NoError(t, f.kube.Get(t.Context(), key, result))
	return result
}

// run creates a credential with a password and the pods that use it.
func (f *fixture) run(t *testing.T, name, engine string) *rotation {
	t.Helper()
	f.create(t, name, func(c *v1alpha1.InstanceCredential) { c.Spec.Engine = engine })
	f.reconcile(t, name)
	r := &rotation{fixture: f, name: name}
	for ordinal := range 3 {
		nextAddress++
		r.ips = append(r.ips, fmt.Sprintf("10.0.0.%d", nextAddress))
		r.startPod(t, ordinal, engine, "1")
	}
	return r
}

func (f *fixture) runRedis(t *testing.T, name string) *rotation {
	t.Helper()
	instance := redistest.NewInstance(func(i *v1alpha1.RedisInstance) { i.Namespace, i.Name, i.UID = "default", name, "" })
	require.NoError(t, f.kube.Create(t.Context(), instance))
	instance.Status.ObservedGeneration = instance.Generation
	for _, condition := range []string{v1alpha1.ConditionAvailable, v1alpha1.ConditionVolumesReady, v1alpha1.ConditionRolloutComplete} {
		meta.SetStatusCondition(&instance.Status.Conditions, metav1.Condition{Type: condition, Status: metav1.ConditionTrue, Reason: "Test"})
	}
	require.NoError(t, f.kube.Status().Update(t.Context(), instance))
	return f.run(t, name, "redis")
}

func (f *fixture) runDragonfly(t *testing.T, name, phase string) *rotation {
	t.Helper()
	object, err := foreignapi.ToUnstructured(&foreignapi.Dragonfly{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name}, Spec: foreignapi.DragonflySpec{Replicas: 3},
	})
	require.NoError(t, err)
	object.SetGroupVersionKind(foreignapi.DragonflyGVK)
	require.NoError(t, f.kube.Create(t.Context(), object))
	f.setDragonflyPhase(t, name, phase)
	return f.run(t, name, "dragonfly")
}

func (f *fixture) setDragonflyPhase(t *testing.T, name, phase string) {
	t.Helper()
	object := &unstructured.Unstructured{}
	object.SetGroupVersionKind(foreignapi.DragonflyGVK)
	require.NoError(t, f.kube.Get(t.Context(), client.ObjectKey{Namespace: "default", Name: name}, object))
	require.NoError(t, unstructured.SetNestedField(object.Object, phase, "status", "phase"))
	if err := f.kube.Status().Update(t.Context(), object); err != nil {
		require.NoError(t, f.kube.Update(t.Context(), object), "the CRD has no status subresource")
	}
}

func (f *fixture) drainEvents() []string {
	var result []string
	for len(f.events) > 0 {
		result = append(result, <-f.events)
	}
	return result
}

func assertCondition(t *testing.T, credential *v1alpha1.InstanceCredential, name string, status metav1.ConditionStatus, reason string) {
	t.Helper()
	condition := meta.FindStatusCondition(credential.Status.Conditions, name)
	require.NotNil(t, condition, name)
	assert.Equal(t, status, condition.Status, name)
	assert.Equal(t, reason, condition.Reason, name)
}

func TestReconciler_Reconcile(t *testing.T) {
	f := newFixture(t)
	t.Run("generates a password once", func(t *testing.T) { testGeneratesOnce(t, f) })
	t.Run("survives a crash before the status is saved", func(t *testing.T) { testCrash(t, f) })
	t.Run("repairs metadata", func(t *testing.T) { testRepair(t, f) })
	t.Run("refuses the secret of someone else", func(t *testing.T) { testForeignSecret(t, f) })
	t.Run("never replaces a lost password", func(t *testing.T) { testLostPassword(t, f) })
	t.Run("invents no password for a running instance", func(t *testing.T) { testRecreated(t, f) })
	t.Run("takes a restored password", func(t *testing.T) { testRestoredPassword(t, f) })
	t.Run("ignores what does not exist", func(t *testing.T) {
		_, err := f.reconciler.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "default", Name: "nobody"}})
		assert.NoError(t, err)
	})
	t.Run("keeps passwords out of the log", func(t *testing.T) {
		password := string(f.secret(t, "once").Data[v1alpha1.SecretKeyPassword])
		require.Positive(t, f.logs.Len())
		for _, entry := range f.logs.All() {
			assert.NotContains(t, entry.ContextMap(), password)
			assert.NotContains(t, entry.Message, password)
		}
	})
}

func testGeneratesOnce(t *testing.T, f *fixture) {
	f.create(t, "once", func(c *v1alpha1.InstanceCredential) { c.Spec.PasswordLength = 40 })
	credential := f.reconcile(t, "once")
	created := f.secret(t, "once")

	assert.Len(t, created.Data[v1alpha1.SecretKeyPassword], 40)
	assert.Equal(t, "1", created.Annotations[naming.AnnotationPasswordVersion])
	assert.Equal(t, naming.ObjectLabels("once", "redis"), created.Labels)
	assert.Equal(t, credential.UID, metav1.GetControllerOf(created).UID)
	assertCondition(t, credential, v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
	assert.EqualValues(t, 1, credential.Status.PasswordVersion)
	assert.EqualValues(t, 1, credential.Status.AcceptedVersion)
	assert.EqualValues(t, 1, credential.Status.FinalizedVersion)

	again := f.reconcile(t, "once")
	assert.Equal(t, credential.ResourceVersion, again.ResourceVersion, "nothing to do")
	assert.Equal(t, created.ResourceVersion, f.secret(t, "once").ResourceVersion, "nothing to do")
}

func testCrash(t *testing.T, f *fixture) {
	f.create(t, "crash")
	credential := f.reconcile(t, "crash")
	password := f.secret(t, "crash").Data
	credential.Status = v1alpha1.InstanceCredentialStatus{}
	require.NoError(t, f.kube.Status().Update(t.Context(), credential))

	credential = f.reconcile(t, "crash")
	assert.Equal(t, password, f.secret(t, "crash").Data)
	assertCondition(t, credential, v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
}

func testRepair(t *testing.T, f *fixture) {
	f.create(t, "repair")
	credential := f.reconcile(t, "repair")
	damaged := f.secret(t, "repair")
	password := damaged.Data
	damaged.Labels = nil
	damaged.Annotations = map[string]string{naming.AnnotationPasswordVersion: "x", "example.com/kept": "yes"}
	require.NoError(t, f.kube.Update(t.Context(), damaged))

	f.reconcile(t, "repair")
	repaired := f.secret(t, "repair")
	assert.Equal(t, password, repaired.Data)
	assert.Equal(t, naming.ObjectLabels("repair", "redis"), repaired.Labels)
	assert.Equal(t, map[string]string{naming.AnnotationPasswordVersion: "1", "example.com/kept": "yes"}, repaired.Annotations)
	assert.Equal(t, credential.UID, metav1.GetControllerOf(repaired).UID)
}

func testForeignSecret(t *testing.T, f *fixture) {
	owner := metav1.OwnerReference{APIVersion: "v1", Kind: "ConfigMap", Name: "x", UID: "1234", Controller: new(true)}
	for name, metadata := range map[string]metav1.ObjectMeta{
		"unlabelled": {},
		"neighbour":  {Labels: naming.ObjectLabels("another", "redis")},
		"owned":      {Labels: naming.ObjectLabels("owned", "redis"), OwnerReferences: []metav1.OwnerReference{owner}},
	} {
		metadata.Namespace, metadata.Name = "default", naming.CredentialsSecret(name)
		foreign := &corev1.Secret{ObjectMeta: metadata, Data: map[string][]byte{v1alpha1.SecretKeyPassword: []byte("theirs")}}
		require.NoError(t, f.kube.Create(t.Context(), foreign))
		f.create(t, name)

		credential := f.reconcile(t, name)
		assertCondition(t, credential, v1alpha1.ConditionSecretReady, metav1.ConditionFalse, "SecretOwnedByOther")
		assertCondition(t, credential, v1alpha1.ConditionReady, metav1.ConditionFalse, "SecretOwnedByOther")
		assert.Equal(t, foreign.ResourceVersion, f.secret(t, name).ResourceVersion, "left alone")
		assert.Contains(t, <-f.events, "Warning SecretOwnedByOther")
		f.reconcile(t, name)
		assert.Empty(t, f.events, "reported once")
	}
}

func testLostPassword(t *testing.T, f *fixture) {
	f.create(t, "corrupt")
	f.reconcile(t, "corrupt")
	corrupt := f.secret(t, "corrupt")
	corrupt.Data = nil
	require.NoError(t, f.kube.Update(t.Context(), corrupt))
	assertCondition(t, f.reconcile(t, "corrupt"), v1alpha1.ConditionSecretReady, metav1.ConditionFalse, "SecretCorrupt")
	assert.Empty(t, f.secret(t, "corrupt").Data)
	assert.Contains(t, <-f.events, "SecretCorrupt")

	f.create(t, "deleted")
	f.reconcile(t, "deleted")
	require.NoError(t, f.kube.Delete(t.Context(), f.secret(t, "deleted")))
	assertCondition(t, f.reconcile(t, "deleted"), v1alpha1.ConditionSecretReady, metav1.ConditionFalse, "SecretMissing")
	assert.Contains(t, <-f.events, "SecretMissing")
}

// Whoever deletes the credential of a running instance deletes the Secret, too. The status
// of the next credential knows nothing about it.
func testRecreated(t *testing.T, f *fixture) {
	for _, r := range []*rotation{f.runRedis(t, "recreated-redis"), f.runDragonfly(t, "recreated-dragonfly", "Ready")} {
		engine := f.secret(t, r.name).Labels[naming.LabelEngine]
		lost := f.secret(t, r.name)
		require.NoError(t, f.kube.Delete(t.Context(), lost.DeepCopy())) // as Kubernetes does
		f.remove(t, r.name)
		f.drainEvents()
		f.create(t, r.name, func(c *v1alpha1.InstanceCredential) { c.Spec.Engine = engine })
		assertCondition(t, f.reconcile(t, r.name), v1alpha1.ConditionSecretReady, metav1.ConditionFalse, "SecretMissing")
		assert.Contains(t, <-f.events, "SecretMissing")

		// The administrator puts it back.
		lost.ObjectMeta = metav1.ObjectMeta{Namespace: "default", Name: lost.Name, Labels: lost.Labels}
		require.NoError(t, f.kube.Create(t.Context(), lost))
		assertCondition(t, f.reconcile(t, r.name), v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
	}

	// Pods that wait for the Secret know no password yet.
	f.create(t, "waiting-pods")
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default", Name: "waiting-pods-server-0",
			Labels: map[string]string{naming.LabelInstance: "waiting-pods", naming.LabelEngine: "redis", naming.LabelComponent: naming.ComponentRedis},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "server", Image: "server"}}},
	}
	require.NoError(t, f.kube.Create(t.Context(), pod))
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{
		{Name: "server", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CreateContainerConfigError"}}},
	}
	require.NoError(t, f.kube.Status().Update(t.Context(), pod))
	assertCondition(t, f.reconcile(t, "waiting-pods"), v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
}

func testRestoredPassword(t *testing.T, f *fixture) {
	require.NoError(t, f.kube.Create(t.Context(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default", Name: naming.CredentialsSecret("deleted"), Labels: naming.ObjectLabels("deleted", "redis"),
		},
		Data: map[string][]byte{v1alpha1.SecretKeyPassword: []byte("restored")},
	}))
	credential := f.reconcile(t, "deleted")
	assertCondition(t, credential, v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
	restored := f.secret(t, "deleted")
	assert.Equal(t, "restored", string(restored.Data[v1alpha1.SecretKeyPassword]))
	assert.Equal(t, credential.UID, metav1.GetControllerOf(restored).UID)
}

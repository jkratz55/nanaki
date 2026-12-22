package redisinstance

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/chart"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/controller/credential"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

const namespace = "redis"

// fixture runs both reconcilers by hand against a real API server. No pods come
// into being there; tests that need some create them.
type fixture struct {
	kube       client.Client
	reconciler *Reconciler
	credential *credential.Reconciler
	events     chan string
	engine     *fakeEngine
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, v1alpha1.AddToScheme(scheme))
	kube := kubetest.Start(t, scheme, "api/crds", "test/fixtures/crds")
	require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}))
	embedded, err := chart.Load()
	require.NoError(t, err)
	recorder := events.NewFakeRecorder(100)
	logger := zaptest.NewLogger(t)
	f := &fixture{kube: kube, events: recorder.Events, engine: &fakeEngine{}, credential: credential.NewReconciler(kube, kube, recorder, logger)}
	f.reconciler = newReconciler(Dependencies{
		Client: kube, Live: kube, Builder: chart.NewBuilder(embedded, "nanaki-system"), Config: config.Default(),
		Capabilities: chart.Capabilities{KubeVersion: "v1.37.0", Certificates: true},
		Recorder:     recorder, Metrics: prometheus.NewRegistry(), Clock: clock.NewFake(testTime), Logger: logger,
	}, f.engine)
	return f
}

func (f *fixture) create(t *testing.T, name string, changes ...func(*v1alpha1.RedisInstance)) *v1alpha1.RedisInstance {
	t.Helper()
	instance := redistest.NewInstance(append(changes, func(i *v1alpha1.RedisInstance) { i.Name, i.UID = name, "" })...)
	require.NoError(t, f.kube.Create(t.Context(), instance))
	return instance
}

func (f *fixture) reconcile(t *testing.T, name string) (*v1alpha1.RedisInstance, ctrl.Result) {
	t.Helper()
	result, err := f.reconciler.Reconcile(t.Context(), request(name))
	require.NoError(t, err)
	instance := &v1alpha1.RedisInstance{}
	if err := f.kube.Get(t.Context(), request(name).NamespacedName, instance); !apierrors.IsNotFound(err) {
		require.NoError(t, err)
	}
	return instance, result
}

// converge reconciles until everything is applied.
func (f *fixture) converge(t *testing.T, name string) *v1alpha1.RedisInstance {
	t.Helper()
	f.reconcile(t, name)
	_, err := f.credential.Reconcile(t.Context(), request(name))
	require.NoError(t, err)
	instance, _ := f.reconcile(t, name)
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionTrue, "Applied")
	return instance
}

func request(name string) reconcile.Request {
	return reconcile.Request{NamespacedName: client.ObjectKey{Namespace: namespace, Name: name}}
}

func (f *fixture) exists(t *testing.T, object client.Object, name string) bool {
	t.Helper()
	err := f.kube.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: name}, object)
	if apierrors.IsNotFound(err) {
		return false
	}
	require.NoError(t, err)
	return true
}

func assertCondition(t *testing.T, instance *v1alpha1.RedisInstance, name string, status metav1.ConditionStatus, reason string) {
	t.Helper()
	condition := meta.FindStatusCondition(instance.Status.Conditions, name)
	require.NotNil(t, condition, name)
	assert.Equal(t, status, condition.Status, "%s: %s", name, condition.Message)
	assert.Equal(t, reason, condition.Reason, "%s: %s", name, condition.Message)
}

func TestReconciler_Reconcile(t *testing.T) {
	f := newFixture(t)
	t.Run("creates everything", func(t *testing.T) { testCreates(t, f) })
	t.Run("becomes ready", func(t *testing.T) { testBecomesReady(t, f) })
	t.Run("undoes drift and prunes", func(t *testing.T) { testDriftAndPrune(t, f) })
	t.Run("restarts", func(t *testing.T) { testRestart(t, f) })
	t.Run("scales down", func(t *testing.T) { testScaleDown(t, f) })
	t.Run("refuses invalid specs", func(t *testing.T) { testInvalidSpecs(t, f) })
	t.Run("refuses the volumes of an earlier instance", func(t *testing.T) { testStaleVolumes(t, f) })
	t.Run("does nothing while paused", func(t *testing.T) { testPaused(t, f) })
	t.Run("deletes in order", func(t *testing.T) { testDeletion(t, f) })
}

func testCreates(t *testing.T, f *fixture) {
	f.create(t, "creates", redistest.WithNetworkPolicy)
	instance, result := f.reconcile(t, "creates")
	assert.Contains(t, instance.Finalizers, finalizer)
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, "WaitingForCredentials")
	assertCondition(t, instance, v1alpha1.ConditionCredentialsReady, metav1.ConditionFalse, "Pending")
	assert.Equal(t, v1alpha1.PhasePending, instance.Status.Phase)
	assert.Equal(t, unreadyInterval, result.RequeueAfter)
	assert.False(t, f.exists(t, &appsv1.StatefulSet{}, "creates-server"))

	instance = f.converge(t, "creates")
	assert.Equal(t, v1alpha1.PhaseProvisioning, instance.Status.Phase)
	assert.Equal(t, instance.Generation, instance.Status.ObservedGeneration)
	assert.Equal(t, "creates-credentials", instance.Status.CredentialsSecretName)
	assert.NotEmpty(t, instance.Status.ChartVersion)
	assert.Contains(t, instance.Status.Inventory, v1alpha1.InventoryEntry{Group: "apps", Kind: "StatefulSet", Name: "creates-server"})
	assert.Contains(t, instance.Status.Inventory, v1alpha1.InventoryEntry{Group: "networking.k8s.io", Kind: "NetworkPolicy", Name: "creates-redis"})
	statefulSet := &appsv1.StatefulSet{}
	require.True(t, f.exists(t, statefulSet, "creates-server"))
	assert.True(t, metav1.IsControlledBy(statefulSet, instance))
	assert.Equal(t, "1", statefulSet.Spec.Template.Annotations[naming.AnnotationCredentialsVersion])

	again, _ := f.reconcile(t, "creates")
	assert.Equal(t, instance.ResourceVersion, again.ResourceVersion, "nothing to do")
	unchanged := &appsv1.StatefulSet{}
	require.True(t, f.exists(t, unchanged, "creates-server"))
	assert.Equal(t, statefulSet.ResourceVersion, unchanged.ResourceVersion, "nothing to do")
}

// testBecomesReady plays the part of Kubernetes for the instance "creates".
func testBecomesReady(t *testing.T, f *fixture) {
	f.run(t, "creates", "r1")
	f.engine.setMaster(0, 3)
	instance, result := f.reconcile(t, "creates")
	assertCondition(t, instance, v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
	assert.Equal(t, v1alpha1.PhaseReady, instance.Status.Phase)
	assert.Equal(t, "creates-server-0", instance.Status.Master.Pod)
	assert.Equal(t, readyInterval, result.RequeueAfter)

	assert.Len(t, f.engine.cluster.Members, 3)
	assert.Equal(t, "10.0.0.1:26379", f.engine.cluster.Members[1].SentinelAddress)
	assert.Len(t, f.engine.cluster.Announced, 3, "Sentinel names the Services, not the pods")
	assert.Len(t, f.engine.cluster.Passwords, 1)
	f.engine.roles = sentinel.View{}
}

func (f *fixture) createPod(t *testing.T, instance string, ordinal int, statefulSet *appsv1.StatefulSet) {
	t.Helper()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace, Name: naming.RedisPod(instance, ordinal), Labels: statefulSet.Spec.Template.Labels,
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "redis", Image: "redis"}}},
	}
	pod.Annotations = statefulSet.Spec.Template.Annotations
	pod.Labels[appsv1.ControllerRevisionHashLabelKey] = statefulSet.Status.UpdateRevision
	require.NoError(t, f.kube.Create(t.Context(), pod))
	address := fmt.Sprintf("10.0.0.%d", ordinal)
	pod.Status = corev1.PodStatus{
		PodIP: address, PodIPs: []corev1.PodIP{{IP: address}},
		Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
	}
	require.NoError(t, f.kube.Status().Update(t.Context(), pod))
}

func (f *fixture) createClaim(t *testing.T, instance string, ordinal int) {
	t.Helper()
	size := corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("2Gi")}
	claim := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: naming.RedisDataVolumeClaim(instance, ordinal)},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: size},
		},
	}
	require.NoError(t, f.kube.Create(t.Context(), claim))
	claim.Status = corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound, Capacity: size}
	require.NoError(t, f.kube.Status().Update(t.Context(), claim))
}

func testDriftAndPrune(t *testing.T, f *fixture) {
	f.create(t, "drift", redistest.WithNetworkPolicy, func(i *v1alpha1.RedisInstance) { i.Spec.Replicas = 5 })
	instance := f.converge(t, "drift")
	service := &corev1.Service{}
	require.True(t, f.exists(t, service, "drift-haproxy"))
	service.Spec.Selector = map[string]string{"app": "elsewhere"}
	require.NoError(t, f.kube.Update(t.Context(), service))

	instance.Spec.NetworkPolicy = nil
	instance.Spec.Replicas = 3
	require.NoError(t, f.kube.Update(t.Context(), instance))
	instance, _ = f.reconcile(t, "drift")
	require.True(t, f.exists(t, service, "drift-haproxy"))
	assert.Equal(t, "redis-ha-haproxy", service.Spec.Selector["app"])
	for _, entry := range instance.Status.Inventory {
		assert.NotEqual(t, "NetworkPolicy", entry.Kind)
	}
	assert.False(t, f.exists(t, &networkingv1.NetworkPolicy{}, "drift-redis"))
	assert.True(t, f.exists(t, &corev1.Service{}, "drift-announce-4"), "pod 4 may still be running")
}

// run plays the part of Kubernetes: it processes the StatefulSet and creates the
// pods that are missing.
func (f *fixture) run(t *testing.T, name, revision string) {
	t.Helper()
	statefulSet, proxy := &appsv1.StatefulSet{}, &appsv1.Deployment{}
	require.True(t, f.exists(t, statefulSet, name+"-server"))
	statefulSet.Status = appsv1.StatefulSetStatus{ObservedGeneration: statefulSet.Generation, UpdateRevision: revision}
	require.NoError(t, f.kube.Status().Update(t.Context(), statefulSet))
	require.True(t, f.exists(t, proxy, name+"-haproxy"))
	proxy.Status = appsv1.DeploymentStatus{
		ObservedGeneration: proxy.Generation, Replicas: 3, UpdatedReplicas: 3, ReadyReplicas: 3, AvailableReplicas: 3,
	}
	require.NoError(t, f.kube.Status().Update(t.Context(), proxy))
	for ordinal := range int(*statefulSet.Spec.Replicas) {
		if !f.exists(t, &corev1.Pod{}, naming.RedisPod(name, ordinal)) {
			f.createPod(t, name, ordinal, statefulSet)
		}
		if !f.exists(t, &corev1.PersistentVolumeClaim{}, naming.RedisDataVolumeClaim(name, ordinal)) {
			f.createClaim(t, name, ordinal)
		}
	}
}

// issue plays the part of cert-manager. An empty certificate means that nothing
// was written.
func (f *fixture) issue(t *testing.T, instance, certificate string, conditions ...map[string]any) {
	t.Helper()
	object := foreignapi.NewCertificate()
	require.True(t, f.exists(t, object, naming.Certificate(instance)))
	values := make([]any, len(conditions))
	for i := range conditions {
		values[i] = conditions[i]
	}
	object.Object["status"] = map[string]any{"conditions": values}
	require.NoError(t, f.kube.Status().Update(t.Context(), object))
	if certificate == "" {
		return
	}
	issued := &corev1.Secret{}
	exists := f.exists(t, issued, naming.CertificateSecret(instance))
	issued.Namespace, issued.Name = namespace, naming.CertificateSecret(instance)
	issued.Labels, issued.Type = naming.ObjectLabels(instance, "redis"), corev1.SecretTypeTLS
	issued.Data = map[string][]byte{corev1.TLSCertKey: []byte(certificate), corev1.TLSPrivateKeyKey: []byte("key of " + certificate)}
	if exists {
		require.NoError(t, f.kube.Update(t.Context(), issued))
		return
	}
	require.NoError(t, f.kube.Create(t.Context(), issued))
}

func (f *fixture) assertNoCertificate(t *testing.T, instance string) {
	t.Helper()
	assert.False(t, f.exists(t, foreignapi.NewCertificate(), naming.Certificate(instance)))
	assert.False(t, f.exists(t, &corev1.Secret{}, naming.RedisProxyCertificateSecret(instance)))
	assert.False(t, f.exists(t, &corev1.Secret{}, naming.CertificateSecret(instance)))
}

// drainEvents forgets the events so far and returns their reasons.
func (f *fixture) drainEvents() []string {
	var reasons []string
	for len(f.events) > 0 {
		reasons = append(reasons, strings.Fields(<-f.events)[1])
	}
	return reasons
}

func testRestart(t *testing.T, f *fixture) {
	f.create(t, "restarts")
	f.converge(t, "restarts")
	f.run(t, "restarts", "r1")
	f.engine.setMaster(0, 3)
	instance, _ := f.reconcile(t, "restarts")
	require.Equal(t, v1alpha1.PhaseReady, instance.Status.Phase)
	f.drainEvents()

	const requested = "2026-12-21T15:30:00Z"
	instance.Annotations = map[string]string{naming.AnnotationRestartRequestedAt: requested}
	require.NoError(t, f.kube.Update(t.Context(), instance))
	// Kubernetes has not processed the change, so every pod still looks up to date.
	instance, _ = f.reconcile(t, "restarts")
	assertCondition(t, instance, v1alpha1.ConditionRolloutComplete, metav1.ConditionFalse, "InProgress")
	assert.Empty(t, instance.Status.ObservedRestartRequest)

	for _, pod := range []string{"restarts-server-2", "restarts-server-1", "restarts-server-0"} {
		f.run(t, "restarts", "r2")
		if pod == "restarts-server-0" {
			f.reconcile(t, "restarts")
			assert.Equal(t, []int{0}, f.engine.failedOver, "the master hands over before it is replaced")
		}
		instance, result := f.reconcile(t, "restarts")
		assert.False(t, f.exists(t, &corev1.Pod{}, pod))
		assert.Equal(t, pod, instance.Status.Rollout.Pod)
		assert.Equal(t, v1alpha1.PhaseUpdating, instance.Status.Phase)
		assert.Equal(t, stepInterval, result.RequeueAfter)
		assert.Empty(t, instance.Status.ObservedRestartRequest)
	}
	f.run(t, "restarts", "r2")
	instance, _ = f.reconcile(t, "restarts")
	assert.Equal(t, requested, instance.Status.ObservedRestartRequest)
	assert.Nil(t, instance.Status.Rollout)
	assert.Equal(t, v1alpha1.PhaseReady, instance.Status.Phase)
	assert.Equal(t, []string{
		"PodReplaced", "RolloutStarted", "PodReplaced", "FailoverStarted", "FailoverCompleted", "PodReplaced", "RolloutCompleted",
	}, f.drainEvents())
	f.engine.failedOver = nil
}

func testScaleDown(t *testing.T, f *fixture) {
	f.create(t, "shrinks", func(i *v1alpha1.RedisInstance) { i.Spec.Replicas = 5 })
	f.converge(t, "shrinks")
	f.run(t, "shrinks", "r1")
	f.engine.setMaster(4, 5)
	instance, _ := f.reconcile(t, "shrinks")
	require.Equal(t, v1alpha1.PhaseReady, instance.Status.Phase)
	replicas := func() int32 {
		statefulSet := &appsv1.StatefulSet{}
		require.True(t, f.exists(t, statefulSet, "shrinks-server"))
		return *statefulSet.Spec.Replicas
	}

	instance.Spec.Replicas = 3
	require.NoError(t, f.kube.Update(t.Context(), instance))
	instance, result := f.reconcile(t, "shrinks")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonScalingDown)
	assert.Equal(t, v1alpha1.PhaseUpdating, instance.Status.Phase)
	assert.Equal(t, stepInterval, result.RequeueAfter)
	assert.Equal(t, []int{3, 4}, f.engine.unwilling)
	assert.Empty(t, f.engine.failedOver, "a Sentinel could still choose pod 3")
	assert.Equal(t, 5, f.engine.cluster.Replicas, "all five Sentinels still vote")

	f.engine.unwillingKnown = true
	f.engine.setMaster(4, 5)
	f.reconcile(t, "shrinks")
	assert.Equal(t, []int{4}, f.engine.failedOver)
	assert.EqualValues(t, 5, replicas())
	f.reconcile(t, "shrinks")
	assert.EqualValues(t, 3, replicas())

	// The pods are still running, and need their addresses until they are gone.
	f.run(t, "shrinks", "r1")
	f.reconcile(t, "shrinks")
	assert.True(t, f.exists(t, &corev1.Service{}, "shrinks-announce-4"))
	for _, ordinal := range []int{3, 4} {
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: naming.RedisPod("shrinks", ordinal)}}
		require.NoError(t, f.kube.Delete(t.Context(), pod, client.GracePeriodSeconds(0)))
	}
	f.engine.setMaster(0, 3)
	f.engine.isStale = true
	instance, result = f.reconcile(t, "shrinks")
	assert.Equal(t, v1alpha1.PhaseReady, instance.Status.Phase)
	assert.Equal(t, stepInterval, result.RequeueAfter, "the Sentinels still have to forget the pods")
	for _, ordinal := range []int{3, 4} {
		assert.False(t, f.exists(t, &corev1.Service{}, naming.RedisAnnounceService("shrinks", ordinal)))
		claim := &corev1.PersistentVolumeClaim{}
		assert.True(t, !f.exists(t, claim, naming.RedisDataVolumeClaim("shrinks", ordinal)) || claim.DeletionTimestamp != nil)
	}
	assert.True(t, f.exists(t, &corev1.Service{}, "shrinks-announce-2"))
	claim := &corev1.PersistentVolumeClaim{}
	require.True(t, f.exists(t, claim, "data-shrinks-server-2"))
	assert.Nil(t, claim.DeletionTimestamp)

	f.engine.isStale = false
	_, result = f.reconcile(t, "shrinks")
	assert.Equal(t, readyInterval, result.RequeueAfter)
	f.drainEvents()
	f.engine.roles = sentinel.View{}
}

func testInvalidSpecs(t *testing.T, f *fixture) {
	for name, tt := range map[string]struct {
		change func(*v1alpha1.RedisInstance)
		want   string
	}{
		"other-haproxy": {func(*v1alpha1.RedisInstance) {}, `the name must not end with "-haproxy"`},
		"smuggler": {func(i *v1alpha1.RedisInstance) {
			i.Spec.Config = map[string]v1alpha1.ConfigValue{"requirepass": ""}
		}, `config key "requirepass"`},
	} {
		f.create(t, name, tt.change)
		instance, _ := f.reconcile(t, name)
		assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonInvalidSpec)
		assert.Contains(t, meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReconciled).Message, tt.want)
		assert.Equal(t, v1alpha1.PhaseFailed, instance.Status.Phase)
		assert.False(t, f.exists(t, &v1alpha1.InstanceCredential{}, name))
		assert.Contains(t, <-f.events, "Warning InvalidSpec")
		f.reconcile(t, name)
		assert.Empty(t, f.events, "reported once")
	}
}

func testStaleVolumes(t *testing.T, f *fixture) {
	claim := f.createAfterClaim(t, "stale")
	instance, _ := f.reconcile(t, "stale")
	assertCondition(t, instance, v1alpha1.ConditionVolumesReady, metav1.ConditionFalse, reasonStaleVolumesFound)
	assert.Equal(t, v1alpha1.PhaseFailed, instance.Status.Phase)
	assert.Contains(t, <-f.events, claim)
	assert.False(t, f.exists(t, &appsv1.StatefulSet{}, "stale-server"))
	f.assertDeletionKeeps(t, instance, claim)

	// The guard has not run for a paused instance, but the data is just as foreign.
	claim = f.createAfterClaim(t, "stale-paused", func(i *v1alpha1.RedisInstance) { i.Spec.Paused = true })
	instance, _ = f.reconcile(t, "stale-paused")
	f.assertDeletionKeeps(t, instance, claim)
}

// createAfterClaim creates an instance for which there already is a volume. It
// returns the name of the claim.
func (f *fixture) createAfterClaim(t *testing.T, name string, changes ...func(*v1alpha1.RedisInstance)) string {
	t.Helper()
	f.createClaim(t, name, 1)
	claim := &corev1.PersistentVolumeClaim{}
	require.True(t, f.exists(t, claim, naming.RedisDataVolumeClaim(name, 1)))
	created := f.create(t, name, changes...)
	for !claim.CreationTimestamp.Before(&created.CreationTimestamp) { // They are whole seconds.
		require.NoError(t, f.kube.Delete(t.Context(), created))
		time.Sleep(100 * time.Millisecond)
		created = f.create(t, name, changes...)
	}
	return claim.Name
}

func (f *fixture) assertDeletionKeeps(t *testing.T, instance *v1alpha1.RedisInstance, claimName string) {
	t.Helper()
	require.NoError(t, f.kube.Delete(t.Context(), instance))
	f.reconcile(t, instance.Name)
	assert.False(t, f.exists(t, &v1alpha1.RedisInstance{}, instance.Name))
	claim := &corev1.PersistentVolumeClaim{}
	require.True(t, f.exists(t, claim, claimName))
	assert.Nil(t, claim.DeletionTimestamp)
}

func testPaused(t *testing.T, f *fixture) {
	f.create(t, "paused", func(i *v1alpha1.RedisInstance) { i.Spec.Paused = true })
	instance, result := f.reconcile(t, "paused")
	assertCondition(t, instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, "Paused")
	assert.Zero(t, result)
	assert.False(t, f.exists(t, &v1alpha1.InstanceCredential{}, "paused"))
}

// testDeletion deletes the instance "creates", which has pods and volumes.
func testDeletion(t *testing.T, f *fixture) {
	instance := &v1alpha1.RedisInstance{}
	require.True(t, f.exists(t, instance, "creates"))
	holdBack := &v1alpha1.InstanceCredential{}
	require.True(t, f.exists(t, holdBack, "creates"))
	holdBack.Finalizers = []string{"example.com/slow"}
	require.NoError(t, f.kube.Update(t.Context(), holdBack))
	require.NoError(t, f.kube.Delete(t.Context(), instance))

	instance, result := f.reconcile(t, "creates")
	assert.Equal(t, v1alpha1.PhaseTerminating, instance.Status.Phase)
	assert.Equal(t, deletionInterval, result.RequeueAfter)
	claim := &corev1.PersistentVolumeClaim{}
	require.True(t, f.exists(t, claim, "data-creates-server-0"))
	assert.Nil(t, claim.DeletionTimestamp, "the pods still use the volumes")

	for ordinal := range 3 {
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: naming.RedisPod("creates", ordinal)}}
		require.NoError(t, f.kube.Delete(t.Context(), pod, client.GracePeriodSeconds(0)))
	}
	instance, _ = f.reconcile(t, "creates")
	assert.NotEmpty(t, instance.Finalizers, "the credential still exists")
	// A finalizer of Kubernetes keeps claims until nothing uses them.
	assert.True(t, !f.exists(t, claim, "data-creates-server-0") || claim.DeletionTimestamp != nil)

	require.True(t, f.exists(t, holdBack, "creates"))
	assert.NotNil(t, holdBack.DeletionTimestamp)
	holdBack.Finalizers = nil
	require.NoError(t, f.kube.Update(t.Context(), holdBack))
	f.reconcile(t, "creates")
	assert.False(t, f.exists(t, &v1alpha1.RedisInstance{}, "creates"))
}

func TestInstanceOfPod(t *testing.T) {
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Labels: naming.ObjectLabels("orders-cache", "redis")}}
	assert.Equal(t, []reconcile.Request{request("orders-cache")}, instanceOfPod(t.Context(), pod))
	pod.Labels[naming.LabelEngine] = "dragonfly"
	assert.Empty(t, instanceOfPod(t.Context(), pod))
}

func TestInstanceOfCertificateSecret(t *testing.T) {
	issued := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{
		Namespace: namespace, Name: "orders-cache-tls", Labels: naming.ObjectLabels("orders-cache", "redis"),
	}}
	assert.Equal(t, []reconcile.Request{request("orders-cache")}, instanceOfCertificateSecret(t.Context(), issued))
	issued.Name = "orders-cache-credentials"
	assert.Empty(t, instanceOfCertificateSecret(t.Context(), issued))
}

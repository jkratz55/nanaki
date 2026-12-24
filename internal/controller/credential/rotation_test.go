package credential

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

func TestPhaseOf(t *testing.T) {
	status := func(password, accepted, finalized int64) v1alpha1.InstanceCredentialStatus {
		return v1alpha1.InstanceCredentialStatus{PasswordVersion: password, AcceptedVersion: accepted, FinalizedVersion: finalized}
	}
	idle := map[string][]byte{"password": []byte("b")}
	staged := map[string][]byte{"password": []byte("a"), "next-password": []byte("b")}
	promoted := map[string][]byte{"password": []byte("b"), "previous-password": []byte("a")}
	for name, test := range map[string]struct {
		status v1alpha1.InstanceCredentialStatus
		data   map[string][]byte
		want   v1alpha1.RotationPhase
	}{
		"nothing to do":            {status(2, 2, 2), idle, phaseIdle},
		"next password stored":     {status(1, 1, 1), staged, v1alpha1.RotationApplying},
		"promoted, not in use yet": {status(2, 1, 1), promoted, v1alpha1.RotationApplying},
		"both work":                {status(2, 2, 1), promoted, v1alpha1.RotationDualPassword},
		"pods being replaced":      {status(2, 2, 2), promoted, v1alpha1.RotationFinalizing},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.want, phaseOf(test.status, passwordsOf(&corev1.Secret{Data: test.data})))
		})
	}
}

// rotation is an instance whose password a test rotates.
type rotation struct {
	*fixture
	name string
	ips  []string // of the pods, by ordinal
}

var nextAddress = 0

// startPod creates a pod, or replaces it. It reads its password from the Secret.
func (r *rotation) startPod(t *testing.T, ordinal int, engine, version string) {
	t.Helper()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default", Name: fmt.Sprintf("%s-server-%d", r.name, ordinal),
			Labels:      map[string]string{naming.LabelInstance: r.name, naming.LabelEngine: engine, naming.LabelComponent: naming.ComponentRedis},
			Annotations: map[string]string{naming.AnnotationCredentialsVersion: version},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "server", Image: "server"}}},
	}
	require.NoError(t, client.IgnoreNotFound(r.kube.Delete(t.Context(), pod.DeepCopy(), client.GracePeriodSeconds(0))))
	require.NoError(t, r.kube.Create(t.Context(), pod))
	pod.Status = corev1.PodStatus{
		PodIP: r.ips[ordinal], PodIPs: []corev1.PodIP{{IP: r.ips[ordinal]}},
		Conditions:        []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
		ContainerStatuses: []corev1.ContainerStatus{{Name: "server", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}},
	}
	require.NoError(t, r.kube.Status().Update(t.Context(), pod))
	r.servers.start(r.ips[ordinal], r.password(t, v1alpha1.SecretKeyPassword))
}

// startProxies creates the HAProxy pods, or replaces those there are.
func (r *rotation) startProxies(t *testing.T, version string) {
	t.Helper()
	for i := range 3 {
		r.startProxy(t, i, version, corev1.ConditionTrue)
	}
}

func (r *rotation) startProxy(t *testing.T, i int, version string, isReady corev1.ConditionStatus) {
	t.Helper()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default", Name: fmt.Sprintf("%s-haproxy-%d", r.name, i),
			Labels:      map[string]string{naming.LabelInstance: r.name, naming.LabelEngine: "redis", naming.LabelComponent: naming.ComponentProxy},
			Annotations: map[string]string{naming.AnnotationCredentialsVersion: version},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "haproxy", Image: "haproxy"}}},
	}
	require.NoError(t, client.IgnoreNotFound(r.kube.Delete(t.Context(), pod.DeepCopy(), client.GracePeriodSeconds(0))))
	require.NoError(t, r.kube.Create(t.Context(), pod))
	pod.Status = corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: isReady}}}
	require.NoError(t, r.kube.Status().Update(t.Context(), pod))
}

func (r *rotation) password(t *testing.T, key string) string {
	t.Helper()
	return string(r.secret(t, r.name).Data[key])
}

func (r *rotation) request(t *testing.T, value string) {
	t.Helper()
	credential := &v1alpha1.InstanceCredential{}
	require.NoError(t, r.kube.Get(t.Context(), client.ObjectKey{Namespace: "default", Name: r.name}, credential))
	metav1.SetMetaDataAnnotation(&credential.ObjectMeta, naming.AnnotationRotateRequestedAt, value)
	require.NoError(t, r.kube.Update(t.Context(), credential))
}

// step reconciles and returns when the next look is due.
func (r *rotation) step(t *testing.T) (*v1alpha1.InstanceCredential, time.Duration) {
	t.Helper()
	key := client.ObjectKey{Namespace: "default", Name: r.name}
	result, err := r.reconciler.Reconcile(t.Context(), ctrl.Request{NamespacedName: key})
	require.NoError(t, err)
	credential := &v1alpha1.InstanceCredential{}
	require.NoError(t, r.kube.Get(t.Context(), key, credential))
	// Pods may restart at any time, and must then be able to talk to all others.
	for ordinal, ip := range r.ips {
		if server := r.servers.servers[ip]; !server.isDown && credential.Status.AcceptedVersion == credential.Status.PasswordVersion {
			assert.Contains(t, server.accepts, r.password(t, v1alpha1.SecretKeyPassword), "pod %d refuses a pod that restarts now", ordinal)
		}
	}
	return credential, result.RequeueAfter
}

// server returns what the pod with an ordinal knows.
func (r *rotation) server(ordinal int) *fakeServer { return r.servers.servers[r.ips[ordinal]] }

func TestRotator_Advance(t *testing.T) {
	f := newFixture(t)
	t.Run("rotates Redis with a grace period", func(t *testing.T) { testRedisRotation(t, f) })
	t.Run("waits until HAProxy uses the new password", func(t *testing.T) { testOutdatedProxies(t, f) })
	t.Run("holds a second request back", func(t *testing.T) { testSecondRequest(t, f) })
	t.Run("does not use a password some server refuses", func(t *testing.T) { testUnreachablePod(t, f) })
	t.Run("goes on after a crash", func(t *testing.T) { testCrashes(t, f) })
	t.Run("goes on if the status is lost", func(t *testing.T) { testLostStatus(t, f) })
	t.Run("takes a Secret from an old backup", func(t *testing.T) { testRestoredBackup(t, f) })
	t.Run("takes a Secret that is put back during a rotation", func(t *testing.T) { testRestoredDuringRotation(t, f) })
	t.Run("waits for the instance", func(t *testing.T) { testWaits(t, f) })
	t.Run("rotates Dragonfly at once", func(t *testing.T) { testDragonflyRotation(t, f) })
	t.Run("keeps passwords out of the log and the status", func(t *testing.T) {
		secrets := &corev1.SecretList{}
		require.NoError(t, f.kube.List(t.Context(), secrets))
		credentials := &v1alpha1.InstanceCredentialList{}
		require.NoError(t, f.kube.List(t.Context(), credentials))
		shown := fmt.Sprint(credentials.Items)
		for _, entry := range f.logs.All() {
			shown += fmt.Sprint(entry.Message, entry.ContextMap())
		}
		for _, existing := range secrets.Items {
			for _, password := range existing.Data {
				assert.NotContains(t, shown, string(password))
			}
		}
	})
}

func testRedisRotation(t *testing.T, f *fixture) {
	r := f.runRedis(t, "rotated")
	first := r.password(t, v1alpha1.SecretKeyPassword)
	f.drainEvents()
	r.request(t, "r1")

	credential, wait := r.step(t)
	second := r.password(t, v1alpha1.SecretKeyPassword)
	assert.NotEqual(t, first, second)
	assert.Equal(t, first, r.password(t, v1alpha1.SecretKeyPreviousPassword))
	assert.Empty(t, r.password(t, v1alpha1.SecretKeyNextPassword))
	assert.Equal(t, v1alpha1.RotationDualPassword, credential.Status.Rotation.Phase)
	assert.Equal(t, []int64{2, 2, 1}, versions(credential))
	assertCondition(t, credential, v1alpha1.ConditionApplied, metav1.ConditionTrue, "Applied")
	assert.Equal(t, 30*time.Second, wait)
	for ordinal := range 3 {
		assert.ElementsMatch(t, []string{first, second}, r.server(ordinal).accepts)
		assert.Equal(t, second, r.server(ordinal).forMaster)
		assert.Equal(t, second, r.server(ordinal).sentinel)
	}

	r.startPod(t, 1, "redis", "1")
	assert.NotContains(t, r.server(1).accepts, first)
	r.step(t)
	assert.Contains(t, r.server(1).accepts, first, "it has to work during the whole grace period")
	r.startProxies(t, "2")

	f.clock.Advance(14*time.Minute + 50*time.Second)
	_, wait = r.step(t)
	assert.Equal(t, 10*time.Second, wait, "the grace period ends before the next check")
	f.clock.Advance(10 * time.Second)
	credential, wait = r.step(t)
	assert.Equal(t, v1alpha1.RotationFinalizing, credential.Status.Rotation.Phase)
	assert.Equal(t, []int64{2, 2, 2}, versions(credential))
	assert.Equal(t, 15*time.Second, wait)

	r.startPod(t, 2, "redis", "2")
	r.servers.start(r.ips[0], first) // Its container restarted with the configuration of the pod.
	credential, _ = r.step(t)
	assert.NotContains(t, r.server(2).accepts, first, "a replaced pod must not learn it again")
	assert.Contains(t, r.server(0).accepts, second)
	assert.NotNil(t, credential.Status.Rotation)
	assert.Equal(t, first, r.password(t, v1alpha1.SecretKeyPreviousPassword), "two pods may still need it")

	r.startPod(t, 1, "redis", "2")
	r.startPod(t, 0, "redis", "2")
	credential, _ = r.step(t)
	assert.Nil(t, credential.Status.Rotation)
	assert.Empty(t, r.password(t, v1alpha1.SecretKeyPreviousPassword))
	assert.Equal(t, []string{
		"Normal CredentialsRotated the instance accepts the new password",
		"Normal RotationFinalized the previous password no longer works",
	}, f.drainEvents())

	before := r.secret(t, "rotated").ResourceVersion
	_, wait = r.step(t)
	assert.Equal(t, resyncInterval, wait)
	assert.Equal(t, before, r.secret(t, "rotated").ResourceVersion, "one request, one password")

	restored := r.secret(t, "rotated") // by an administrator, who knows only the password
	restored.Annotations = nil
	require.NoError(t, f.kube.Update(t.Context(), restored))
	for range 2 {
		credential, _ = r.step(t)
	}
	assert.Equal(t, []int64{2, 2, 2}, versions(credential))
	assert.Equal(t, second, r.password(t, v1alpha1.SecretKeyPassword), "the old request must not count again")
}

func versions(credential *v1alpha1.InstanceCredential) []int64 {
	status := credential.Status
	return []int64{status.PasswordVersion, status.AcceptedVersion, status.FinalizedVersion}
}

// Without the previous password, an old HAProxy pod would lose every server and stay ready.
func testOutdatedProxies(t *testing.T, f *fixture) {
	r := f.runRedis(t, "outdated-proxies")
	first := r.password(t, v1alpha1.SecretKeyPassword)
	r.request(t, "r1")
	r.step(t)
	f.clock.Advance(time.Hour)
	assertBothWork := func(why string) {
		r.startPod(t, 1, "redis", "1") // It comes back with the new password only.
		credential, wait := r.step(t)
		assert.Equal(t, v1alpha1.RotationDualPassword, credential.Status.Rotation.Phase, why)
		assert.Equal(t, []int64{2, 2, 1}, versions(credential), why)
		assert.Contains(t, credential.Status.Rotation.Message, "HAProxy pods still use the previous password", why)
		assert.Contains(t, r.server(1).accepts, first, why)
		assert.Equal(t, 30*time.Second, wait, why)
	}
	assertBothWork("there is no HAProxy pod")
	r.startProxy(t, 0, "2", corev1.ConditionFalse)
	assertBothWork("the new one does not work yet")
	r.startProxy(t, 0, "2", corev1.ConditionTrue)
	r.startProxy(t, 1, "1", corev1.ConditionTrue)
	assertBothWork("one is left")

	// A pod that was evicted stays in the list for days.
	evicted := &corev1.Pod{}
	require.NoError(t, f.kube.Get(t.Context(), client.ObjectKey{Namespace: "default", Name: "outdated-proxies-haproxy-1"}, evicted))
	evicted.Status.Phase = corev1.PodFailed
	require.NoError(t, f.kube.Status().Update(t.Context(), evicted))
	credential, _ := r.step(t)
	assert.Equal(t, v1alpha1.RotationFinalizing, credential.Status.Rotation.Phase)
	assert.Empty(t, credential.Status.Rotation.Message)
}

func testSecondRequest(t *testing.T, f *fixture) {
	r := f.runRedis(t, "twice")
	r.request(t, "r1")
	r.step(t)
	f.drainEvents()
	password := r.password(t, v1alpha1.SecretKeyPassword)
	r.request(t, "r2")
	for range 2 {
		credential, _ := r.step(t)
		assertCondition(t, credential, v1alpha1.ConditionApplied, metav1.ConditionFalse, reasonAlreadyInProgress)
	}
	assert.Len(t, f.drainEvents(), 1, "reported once")

	f.clock.Advance(15 * time.Minute)
	r.startProxies(t, "2")
	credential, _ := r.step(t)
	assert.Equal(t, v1alpha1.RotationFinalizing, credential.Status.Rotation.Phase)
	assert.Equal(t, password, r.password(t, v1alpha1.SecretKeyPassword), "pods still depend on the previous one")
	for ordinal := range 3 {
		r.startPod(t, ordinal, "redis", "2")
	}
	_, wait := r.step(t)
	assert.Equal(t, conflictRetryInterval, wait)
	credential, _ = r.step(t)
	assert.Equal(t, []int64{3, 3, 2}, versions(credential), "it starts by itself")
}

func testUnreachablePod(t *testing.T, f *fixture) {
	r := f.runRedis(t, "partial")
	first := r.password(t, v1alpha1.SecretKeyPassword)
	r.server(1).isDown = true
	r.request(t, "r1")
	credential, wait := r.step(t)
	assertCondition(t, credential, v1alpha1.ConditionApplied, metav1.ConditionFalse, reasonPartiallyApplied)
	assert.Contains(t, credential.Status.Rotation.Message, "partial-server-1")
	assert.NotContains(t, credential.Status.Rotation.Message, "partial-server-0")
	assert.Equal(t, 30*time.Second, wait)
	assert.Equal(t, first, r.password(t, v1alpha1.SecretKeyPassword), "a pod that restarts now must be able to join")
	next := r.password(t, v1alpha1.SecretKeyNextPassword)

	r.server(1).isDown = false
	f.servers.refuse = func(server *fakeServer, change redisChange) bool {
		return !change.forMaster.IsEmpty() && server == r.server(2)
	}
	credential, _ = r.step(t)
	assert.Equal(t, []int64{2, 1, 1}, versions(credential))
	assertCondition(t, credential, v1alpha1.ConditionApplied, metav1.ConditionFalse, reasonPartiallyApplied)
	for ordinal := range 3 {
		assert.Contains(t, r.server(ordinal).accepts, next)
	}
	f.servers.refuse = nil
	credential, _ = r.step(t)
	assert.Equal(t, []int64{2, 2, 1}, versions(credential))
	assert.Equal(t, next, r.password(t, v1alpha1.SecretKeyPassword), "the same password all the time")
}

// A crash may happen after any change of the Secret, before the status is saved.
func testCrashes(t *testing.T, f *fixture) {
	r := f.runRedis(t, "crashes")
	r.request(t, "r1")
	r.server(0).isDown = true // stops right after the next password has been stored
	saved := v1alpha1.InstanceCredentialStatus{PasswordVersion: 1, AcceptedVersion: 1, FinalizedVersion: 1}
	r.step(t)
	next := r.password(t, v1alpha1.SecretKeyNextPassword)
	r.setStatus(t, saved)
	r.server(0).isDown = false
	r.step(t)
	assert.Equal(t, next, r.password(t, v1alpha1.SecretKeyPassword), "no second password for the same request")

	r.setStatus(t, saved)
	credential, _ := r.step(t)
	assert.Equal(t, next, r.password(t, v1alpha1.SecretKeyPassword))
	assert.Equal(t, []int64{2, 2, 1}, versions(credential))
	assert.Equal(t, v1alpha1.RotationDualPassword, credential.Status.Rotation.Phase)
}

func (r *rotation) setStatus(t *testing.T, status v1alpha1.InstanceCredentialStatus) {
	t.Helper()
	credential := &v1alpha1.InstanceCredential{}
	require.NoError(t, r.kube.Get(t.Context(), client.ObjectKey{Namespace: "default", Name: r.name}, credential))
	credential.Status = status
	require.NoError(t, r.kube.Status().Update(t.Context(), credential))
}

func testLostStatus(t *testing.T, f *fixture) {
	r := f.runRedis(t, "amnesia")
	r.request(t, "r1")
	r.step(t)
	password := r.password(t, v1alpha1.SecretKeyPassword)
	r.setStatus(t, v1alpha1.InstanceCredentialStatus{})
	credential, _ := r.step(t)
	assert.Equal(t, []int64{2, 2, 1}, versions(credential), "the grace period starts again")
	assert.Equal(t, "r1", credential.Status.ObservedRotationRequest)

	f.clock.Advance(15 * time.Minute)
	r.startProxies(t, "2")
	r.step(t)
	for ordinal := range 3 {
		r.startPod(t, ordinal, "redis", "2")
	}
	r.step(t)
	r.setStatus(t, v1alpha1.InstanceCredentialStatus{})
	credential, _ = r.step(t)
	assert.Equal(t, []int64{2, 2, 2}, versions(credential))
	assert.Nil(t, credential.Status.Rotation)
	assert.Equal(t, password, r.password(t, v1alpha1.SecretKeyPassword))
}

// restore puts a Secret back as it was in a backup.
func (r *rotation) restore(t *testing.T, backup *corev1.Secret) {
	t.Helper()
	require.NoError(t, r.kube.Delete(t.Context(), r.secret(t, r.name)))
	require.NoError(t, r.kube.Create(t.Context(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: backup.Namespace, Name: backup.Name, Labels: backup.Labels, Annotations: backup.Annotations},
		Data:       backup.Data,
	}))
}

// rotate takes a rotation to its end, as the other controllers and Kubernetes would.
func (r *rotation) rotate(t *testing.T, request, version string) {
	t.Helper()
	r.request(t, request)
	credential, _ := r.step(t)
	require.NotNil(t, credential.Status.Rotation)
	require.Equal(t, v1alpha1.RotationDualPassword, credential.Status.Rotation.Phase, "the old password has to work for a while")
	r.startProxies(t, version)
	r.clock.Advance(15 * time.Minute)
	credential, _ = r.step(t)
	require.NotNil(t, credential.Status.Rotation, "the pods still have to be replaced")
	require.Equal(t, v1alpha1.RotationFinalizing, credential.Status.Rotation.Phase)
	for ordinal := range 3 {
		r.startPod(t, ordinal, "redis", version)
	}
	credential, _ = r.step(t)
	require.Nil(t, credential.Status.Rotation)
}

// The backup has the right password, but the version and the request of an earlier one.
func testRestoredBackup(t *testing.T, f *fixture) {
	r := f.runRedis(t, "backup")
	backup := r.secret(t, "backup")
	r.rotate(t, "r1", "2")
	r.rotate(t, "r2", "3")
	backup.Data = r.secret(t, "backup").Data
	r.restore(t, backup)
	credential, _ := r.step(t)
	assert.Equal(t, []int64{3, 3, 3}, versions(credential), "it is the password that all have")
	assert.Nil(t, credential.Status.Rotation, "nobody has asked for another one")

	old := r.password(t, v1alpha1.SecretKeyPassword)
	r.rotate(t, "r3", "4")
	assert.Equal(t, "4", r.secret(t, "backup").Annotations[naming.AnnotationPasswordVersion])
	for ordinal := range 3 {
		assert.NotContains(t, r.server(ordinal).accepts, old, "pod %d", ordinal)
	}
}

// Then HAProxy may have another password than the one that was restored.
func testRestoredDuringRotation(t *testing.T, f *fixture) {
	r := f.runRedis(t, "halfway")
	backup := r.secret(t, "halfway")
	first := r.password(t, v1alpha1.SecretKeyPassword)
	r.request(t, "r1")
	r.step(t)
	r.startProxies(t, "2")
	r.restore(t, backup)

	credential, _ := r.step(t)
	assert.Equal(t, []int64{3, 3, 1}, versions(credential), "it is brought into use like a new one")
	r.clock.Advance(15 * time.Minute)
	credential, _ = r.step(t)
	require.NotNil(t, credential.Status.Rotation)
	assert.Contains(t, credential.Status.Rotation.Message, "HAProxy", "it still uses the other password")
	r.startProxies(t, "3")
	credential, _ = r.step(t)
	assert.Equal(t, []int64{3, 3, 3}, versions(credential), "this makes the RedisInstance replace its pods")
	assert.Equal(t, first, r.password(t, v1alpha1.SecretKeyPassword))
}

func testWaits(t *testing.T, f *fixture) {
	r := f.runRedis(t, "busy")
	r.request(t, "r1")
	instance := &v1alpha1.RedisInstance{}
	key := client.ObjectKey{Namespace: "default", Name: "busy"}
	for _, condition := range []string{v1alpha1.ConditionAvailable, v1alpha1.ConditionVolumesReady, v1alpha1.ConditionRolloutComplete} {
		for _, status := range []metav1.ConditionStatus{metav1.ConditionFalse, metav1.ConditionTrue} {
			require.NoError(t, f.kube.Get(t.Context(), key, instance))
			meta.SetStatusCondition(&instance.Status.Conditions, metav1.Condition{Type: condition, Status: status, Reason: "Test"})
			require.NoError(t, f.kube.Status().Update(t.Context(), instance))
			if status == metav1.ConditionFalse {
				r.assertWaiting(t)
			}
		}
	}
	instance.Spec.Paused = true
	require.NoError(t, f.kube.Update(t.Context(), instance))
	r.assertWaiting(t)
	instance.Spec.Paused = false
	require.NoError(t, f.kube.Update(t.Context(), instance))
	r.assertWaiting(t) // The change has not been observed.
	instance.Status.ObservedGeneration = instance.Generation
	// These may stay like this for good, and have nothing to do with the password.
	for name, reason := range map[string]string{
		v1alpha1.ConditionVolumesReady: "ExpansionNotSupported", v1alpha1.ConditionCertificateReady: "Failed", v1alpha1.ConditionReady: "Failed",
	} {
		meta.SetStatusCondition(&instance.Status.Conditions, metav1.Condition{Type: name, Status: metav1.ConditionFalse, Reason: reason})
	}
	require.NoError(t, f.kube.Status().Update(t.Context(), instance))
	credential, _ := r.step(t)
	assert.Equal(t, []int64{2, 2, 1}, versions(credential))
}

func (r *rotation) assertWaiting(t *testing.T) {
	t.Helper()
	before := r.secret(t, r.name).ResourceVersion
	credential, wait := r.step(t)
	assertCondition(t, credential, v1alpha1.ConditionApplied, metav1.ConditionFalse, reasonWaitingForInstance)
	assert.Equal(t, obstacleRetryInterval, wait)
	assert.Equal(t, before, r.secret(t, r.name).ResourceVersion, "nothing is generated")
}

func testDragonflyRotation(t *testing.T, f *fixture) {
	r := f.runDragonfly(t, "fly", foreignapi.DragonflyPhaseRollingUpdate)
	first := r.password(t, v1alpha1.SecretKeyPassword)
	r.request(t, "r1")
	r.assertWaiting(t)

	f.setDragonflyPhase(t, "fly", foreignapi.DragonflyPhaseReady)
	r.server(1).isDown = true
	credential, _ := r.step(t)
	assertCondition(t, credential, v1alpha1.ConditionApplied, metav1.ConditionFalse, reasonPartiallyApplied)
	assert.Equal(t, []int64{2, 1, 1}, versions(credential))
	second := r.password(t, v1alpha1.SecretKeyPassword)

	r.server(1).isDown = false
	credential, _ = r.step(t)
	assert.Equal(t, []int64{2, 2, 2}, versions(credential))
	assert.Nil(t, credential.Status.Rotation)
	assert.Empty(t, r.password(t, v1alpha1.SecretKeyPreviousPassword))
	for ordinal := range 3 {
		assert.Equal(t, []string{second}, r.server(ordinal).accepts)
	}
	assert.False(t, slices.Contains(r.server(0).accepts, first))
}

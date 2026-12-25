package inventory

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
)

// readRelease returns the objects of a release "old" of the chart, as they were in a
// cluster (see testdata/README.md). The StatefulSet is an hour old.
func readRelease(t *testing.T) (*appsv1.StatefulSet, surroundings) {
	t.Helper()
	content, err := os.ReadFile("testdata/redis-ha-release.json")
	require.NoError(t, err)
	var list struct{ Items []json.RawMessage }
	require.NoError(t, json.Unmarshal(content, &list))
	around := newSurroundings()
	var statefulSet *appsv1.StatefulSet
	for _, item := range list.Items {
		object, err := runtime.Decode(scheme.Codecs.UniversalDeserializer(), item)
		require.NoError(t, err)
		switch object := object.(type) {
		case *appsv1.StatefulSet:
			statefulSet = object
		case *corev1.Service:
			around.services[client.ObjectKeyFromObject(object)] = object
		case *corev1.Pod:
			around.pods[object.Namespace] = append(around.pods[object.Namespace], object)
		}
	}
	require.NotNil(t, statefulSet)
	around.now = statefulSet.CreationTimestamp.Add(time.Hour)
	return statefulSet, around
}

func TestIsRelease(t *testing.T) {
	statefulSet, _ := readRelease(t)
	apps := []string{"other", "redis-ha"}
	assert.True(t, isRelease(statefulSet, apps))
	assert.False(t, isRelease(statefulSet, []string{"other"}))
	owned := statefulSet.DeepCopy()
	owned.OwnerReferences = []metav1.OwnerReference{{Kind: "Something"}}
	assert.True(t, isRelease(owned, apps))
	owned.OwnerReferences = append(owned.OwnerReferences, metav1.OwnerReference{Kind: "RedisInstance"})
	assert.False(t, isRelease(owned, apps))
	delete(statefulSet.Spec.Template.Labels, "release")
	assert.False(t, isRelease(statefulSet, apps))
}

func TestBuildRedisHARelease(t *testing.T) {
	statefulSet, around := readRelease(t)
	around.pods["legacy"] = append(around.pods["legacy"], &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "new-redis-ha-server-0", Labels: map[string]string{"app": "redis-ha", "release": "new"},
	}}, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "new-redis-ha-haproxy-1", Labels: map[string]string{"app": "redis-ha-haproxy", "release": "new"},
	}})
	instance := buildRedisHARelease(statefulSet, around)
	assert.Equal(t, agentpb.Phase_PHASE_READY, instance.GetPhase(), instance.GetMessage())
	ref := instance.GetRef()
	assert.Equal(t, []string{"legacy", "old-redis-ha", string(statefulSet.UID)}, []string{ref.GetNamespace(), ref.GetName(), ref.GetUid()})
	assert.Equal(t, "8.12.2-alpine", instance.GetVersion())
	assert.Equal(t, []int32{3, 3}, []int32{instance.GetDesiredReplicas(), instance.GetReadyReplicas()})
	assert.Equal(t, []int64{300 << 20, 50, 1 << 30}, []int64{instance.GetMemoryBytes(), instance.GetCpuMillis(), instance.GetStorageBytes()})
	assert.Equal(t, []int64{2, 2}, []int64{instance.GetGeneration(), instance.GetObservedGeneration()})
	components := map[agentpb.Component]int{}
	for _, pod := range instance.GetPods() {
		components[pod.GetComponent()]++
		assert.True(t, pod.GetReady(), pod.GetName())
		assert.True(t, pod.GetUpToDate(), pod.GetName())
		assert.NotEmpty(t, pod.GetImage(), pod.GetName())
	}
	assert.Equal(t, map[agentpb.Component]int{agentpb.Component_COMPONENT_ENGINE: 3, agentpb.Component_COMPONENT_PROXY: 3}, components)
	endpoints := instance.GetEndpoints()
	assert.Equal(t, []string{
		"old-redis-ha-haproxy.legacy.svc.cluster.local", "old-redis-ha-haproxy.legacy.svc.cluster.local",
		"old-redis-ha.legacy.svc.cluster.local", "group of legacy/old-redis-ha",
	}, []string{endpoints.GetPrimaryHost(), endpoints.GetReadOnlyHost(), endpoints.GetSentinelHost(), endpoints.GetSentinelMasterGroup()})
	assert.Equal(t, []int32{6379, 6380, 26379}, []int32{endpoints.GetPrimaryPort(), endpoints.GetReadOnlyPort(), endpoints.GetSentinelPort()})
	assert.True(t, instance.GetCredentials().GetAuthEnabled())
	assert.Equal(t, []string{"old-redis-ha", "auth"},
		[]string{instance.GetCredentials().GetSecretName(), instance.GetCredentials().GetSecretKey()})
}

func TestBuildRedisHARelease_WithoutReadyProxies(t *testing.T) {
	statefulSet, around := readRelease(t)
	for _, pod := range around.pods["legacy"] {
		if pod.Labels["app"] == "redis-ha-haproxy" {
			pod.Status.Conditions, pod.Status.ContainerStatuses = nil, nil
		}
	}
	assert.Equal(t, agentpb.Phase_PHASE_DEGRADED, buildRedisHARelease(statefulSet, around).GetPhase())
	clear(around.services)
	assert.Equal(t, agentpb.Phase_PHASE_READY, buildRedisHARelease(statefulSet, around).GetPhase(), "clients use Sentinel")
}

func TestBuildRedisHARelease_Roles(t *testing.T) {
	statefulSet, around := readRelease(t)
	first := around.pods["legacy"][0]
	for _, pod := range around.pods["legacy"] {
		if pod.Name == "old-redis-ha-server-0" {
			first = pod
		}
	}
	around.roles = map[instanceKey]access.Roles{
		{agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, "legacy", "old-redis-ha"}: {ByPod: map[access.Pod]agentpb.Role{
			{Name: first.Name, IP: first.Status.PodIP}: agentpb.Role_ROLE_MASTER, {Name: "old-redis-ha-server-1", IP: "0.0.0.0"}: agentpb.Role_ROLE_REPLICA,
		}},
	}
	instance := buildRedisHARelease(statefulSet, around)
	assert.Equal(t, agentpb.Role_ROLE_MASTER, instance.GetPods()[0].GetRole())
	assert.Zero(t, instance.GetPods()[1].GetRole(), "a pod of the same name that is gone")
	assert.Equal(t, agentpb.Phase_PHASE_DEGRADED, instance.GetPhase())
	assert.Equal(t, "the pods do not agree on a master", instance.GetMessage())
}

func TestBuildRedisHARelease_WithoutOptionalParts(t *testing.T) {
	statefulSet, around := readRelease(t)
	clear(around.services)
	statefulSet.Spec.Replicas, statefulSet.Spec.VolumeClaimTemplates = nil, nil
	for i := range statefulSet.Spec.Template.Spec.Containers {
		statefulSet.Spec.Template.Spec.Containers[i].Env = []corev1.EnvVar{{Name: "AUTH", Value: "plain"}, {Name: "OTHER"}}
	}
	instance := buildRedisHARelease(statefulSet, around)
	assert.Equal(t, int32(1), instance.GetDesiredReplicas())
	assert.Zero(t, instance.GetStorageBytes())
	assert.False(t, instance.GetCredentials().GetAuthEnabled())
	assert.Empty(t, instance.GetEndpoints().GetPrimaryHost())
	assert.Empty(t, instance.GetEndpoints().GetReadOnlyHost())
	assert.NotEmpty(t, instance.GetEndpoints().GetSentinelHost())
}

func TestReleasePhase(t *testing.T) {
	pods := func(outdated int) []*agentpb.PodInfo {
		found := []*agentpb.PodInfo{{UpToDate: true}, {UpToDate: true}, {UpToDate: true}}
		for i := range outdated {
			found[i].UpToDate = false
		}
		return found
	}
	settled := access.Roles{Master: &access.PodTarget{}, ByPod: map[access.Pod]agentpb.Role{{}: agentpb.Role_ROLE_MASTER}}
	divided := access.Roles{ByPod: settled.ByPod}
	for name, test := range map[string]struct {
		ready, observed int32
		outdated        int
		deleted, young  bool
		noProxy, noPods bool
		roles           access.Roles
		want            agentpb.Phase
		message         string
	}{
		"ready":                  {ready: 3, observed: 2, roles: settled, want: agentpb.Phase_PHASE_READY},
		"nobody was asked":       {ready: 3, observed: 2, want: agentpb.Phase_PHASE_READY},
		"no HAProxy":             {ready: 3, observed: 2, noProxy: true, roles: settled, want: agentpb.Phase_PHASE_DEGRADED, message: "no HAProxy pod is ready, so clients cannot connect"},
		"no HAProxy yet":         {ready: 3, observed: 2, noProxy: true, young: true, roles: settled, want: agentpb.Phase_PHASE_PROVISIONING, message: "3/3 pods ready"},
		"nothing at all":         {noPods: true, observed: 2, young: true, want: agentpb.Phase_PHASE_DEGRADED, message: "it is scaled down to no pods at all"},
		"no master":              {ready: 3, observed: 2, roles: divided, want: agentpb.Phase_PHASE_DEGRADED, message: "the pods do not agree on a master"},
		"no master yet":          {ready: 3, observed: 2, roles: divided, young: true, want: agentpb.Phase_PHASE_PROVISIONING, message: "3/3 pods ready"},
		"one is away":            {ready: 2, observed: 2, roles: settled, want: agentpb.Phase_PHASE_DEGRADED, message: "2/3 pods ready"},
		"starting":               {ready: 2, observed: 2, young: true, want: agentpb.Phase_PHASE_PROVISIONING, message: "2/3 pods ready"},
		"a change not seen yet":  {ready: 3, observed: 1, roles: settled, want: agentpb.Phase_PHASE_UPDATING, message: "3/3 pods up to date"},
		"a change being applied": {ready: 2, observed: 2, outdated: 1, young: true, want: agentpb.Phase_PHASE_UPDATING, message: "2/3 pods up to date"},
		"deleted":                {ready: 3, observed: 1, outdated: 1, deleted: true, want: agentpb.Phase_PHASE_TERMINATING},
	} {
		instance := &agentpb.Instance{
			Generation: 2, ObservedGeneration: int64(test.observed), DesiredReplicas: 3, ReadyReplicas: test.ready, Pods: pods(test.outdated),
		}
		if test.noPods {
			instance.DesiredReplicas, instance.Pods = 0, nil
		}
		phase, message := releasePhase(instance, releaseState{
			isDeleted: test.deleted, isStarting: test.young, lacksProxy: test.noProxy, roles: test.roles,
		})
		assert.Equal(t, test.want, phase, name)
		assert.Equal(t, test.message, message, name)
	}
}

func TestServicePort(t *testing.T) {
	service := &corev1.Service{Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "a", Port: 1}, {Name: "b", Port: 2}}}}
	assert.Equal(t, []int32{2, 0}, []int32{servicePort(service, "b"), servicePort(service, "c")})
	assert.Equal(t, []int32{2, 0}, []int32{servicePortNumber(service, 2), servicePortNumber(service, 3)})
}

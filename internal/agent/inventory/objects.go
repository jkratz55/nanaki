package inventory

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
)

// objects is everything the inventory looks at, as of one moment. It is shared with the
// caches, so nobody may change it.
type objects struct {
	redisInstances []v1alpha1.RedisInstance
	dragonflies    []*foreignapi.Dragonfly
	statefulSets   map[types.NamespacedName]*appsv1.StatefulSet
	services       map[types.NamespacedName]*corev1.Service
	credentials    map[types.NamespacedName]*v1alpha1.InstanceCredential
	// certificates are by the Secret that cert-manager keeps them in.
	certificates map[types.NamespacedName]*foreignapi.Certificate
	pods         map[string][]*corev1.Pod // by namespace
	// unreadable are the Dragonfly resources that this version of the Agent does not
	// understand.
	unreadable map[types.NamespacedName]error
}

func newObjects() *objects {
	return &objects{
		statefulSets: map[types.NamespacedName]*appsv1.StatefulSet{},
		services:     map[types.NamespacedName]*corev1.Service{},
		credentials:  map[types.NamespacedName]*v1alpha1.InstanceCredential{},
		certificates: map[types.NamespacedName]*foreignapi.Certificate{},
		pods:         map[string][]*corev1.Pod{},
		unreadable:   map[types.NamespacedName]error{},
	}
}

// podsWhere returns the pods in the namespace for which matches is true.
func (o *objects) podsWhere(namespace string, matches func(*corev1.Pod) bool) []*corev1.Pod {
	var found []*corev1.Pod
	for _, pod := range o.pods[namespace] {
		if matches(pod) {
			found = append(found, pod)
		}
	}
	return found
}

// hasLabels returns a condition for podsWhere.
func hasLabels(labels map[string]string) func(*corev1.Pod) bool {
	return func(pod *corev1.Pod) bool {
		for key, value := range labels {
			if pod.Labels[key] != value {
				return false
			}
		}
		return true
	}
}

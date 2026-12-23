package commands

import (
	"cmp"
	"context"
	"slices"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	maxEvents   = 200
	maxEventAge = time.Hour
)

// eventSource answers with what Kubernetes has recorded about the objects of an instance.
type eventSource struct {
	kubernetes client.Client
	pageSize   int64 // how many events to read at a time
}

type kubernetesEvent struct {
	Type      string     `json:"type"`
	Reason    string     `json:"reason"`
	Message   string     `json:"message"`
	Object    string     `json:"object"`
	Count     int32      `json:"count"`
	FirstSeen *time.Time `json:"firstSeen"`
	LastSeen  *time.Time `json:"lastSeen"`
}

func (s eventSource) ask(ctx context.Context, question question) (answer, error) {
	owned, err := s.objectsOf(ctx, question.instance)
	if err != nil {
		return answer{}, newKubernetesFailure(err)
	}
	found := []kubernetesEvent{}
	list := &corev1.EventList{}
	for {
		err := s.kubernetes.List(ctx, list, client.InNamespace(question.instance.GetRef().GetNamespace()),
			client.Limit(s.pageSize), client.Continue(list.Continue))
		if err != nil {
			return answer{}, newKubernetesFailure(err)
		}
		for i := range list.Items {
			// Instances of several teams share a namespace, and the name of one can be the
			// beginning of another's.
			if !owned[list.Items[i].InvolvedObject.UID] {
				continue
			}
			event := describeEvent(&list.Items[i])
			if event.LastSeen != nil && time.Since(*event.LastSeen) <= maxEventAge {
				found = append(found, event)
			}
		}
		if list.Continue == "" {
			break
		}
	}
	slices.SortStableFunc(found, func(a, b kubernetesEvent) int { return b.LastSeen.Compare(*a.LastSeen) })
	return answer{data: map[string]any{"events": found[:min(len(found), maxEvents)]}}, nil
}

// objectsOf returns the UIDs of all objects that belong to an instance.
func (s eventSource) objectsOf(ctx context.Context, instance *agentpb.Instance) (map[types.UID]bool, error) {
	ref := instance.GetRef()
	owned := map[types.UID]bool{types.UID(ref.GetUid()): true}
	add := func(kind schema.GroupVersionKind, name string) error {
		object := &metav1.PartialObjectMetadata{}
		object.SetGroupVersionKind(kind)
		err := s.kubernetes.Get(ctx, client.ObjectKey{Namespace: ref.GetNamespace(), Name: name}, object)
		if err == nil {
			owned[object.UID] = true
		}
		if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) { // not every instance has everything
			return nil
		}
		return err
	}
	for _, object := range relatedObjects(instance) {
		if err := add(object.kind, object.name); err != nil {
			return nil, err
		}
	}
	for _, info := range instance.GetPods() {
		pod := &corev1.Pod{}
		err := s.kubernetes.Get(ctx, client.ObjectKey{Namespace: ref.GetNamespace(), Name: info.GetName()}, pod)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		owned[pod.UID] = true
		if owner := metav1.GetControllerOf(pod); owner != nil {
			owned[owner.UID] = true // For a proxy this is the ReplicaSet, which says why there is no pod.
		}
		for _, volume := range pod.Spec.Volumes {
			if volume.PersistentVolumeClaim == nil {
				continue
			}
			if err := add(corev1.SchemeGroupVersion.WithKind("PersistentVolumeClaim"), volume.PersistentVolumeClaim.ClaimName); err != nil {
				return nil, err
			}
		}
	}
	return owned, nil
}

type namedObject struct {
	kind schema.GroupVersionKind
	name string
}

// relatedObjects returns the objects of an instance whose names follow from its own. They
// may not exist.
func relatedObjects(instance *agentpb.Instance) []namedObject {
	name := instance.GetRef().GetName()
	statefulSet, deployment := appsv1.SchemeGroupVersion.WithKind("StatefulSet"), appsv1.SchemeGroupVersion.WithKind("Deployment")
	objects := []namedObject{{statefulSet, naming.RedisStatefulSet(name)}, {deployment, naming.RedisProxy(name)}}
	isManaged := instance.GetRef().GetKind() == agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE
	if instance.GetRef().GetKind() == agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY {
		objects = []namedObject{{statefulSet, name}}
		isManaged = instance.GetLabels()[naming.LabelInstance] == name
	}
	if isManaged {
		objects = append(objects, namedObject{v1alpha1.GroupVersion.WithKind("InstanceCredential"), name},
			namedObject{foreignapi.CertificateGVK, naming.Certificate(name)})
	}
	return objects
}

// describeEvent reads an event, of which there are two forms: with a count and two times, or
// with the time of the first and a series of those that followed.
func describeEvent(event *corev1.Event) kubernetesEvent {
	first, last := event.FirstTimestamp.Time, event.LastTimestamp.Time
	count := event.Count
	if first.IsZero() {
		first = event.EventTime.Time
	}
	if event.EventTime.After(last) {
		last = event.EventTime.Time
	}
	if event.Series != nil {
		count = max(count, event.Series.Count)
		if event.Series.LastObservedTime.After(last) {
			last = event.Series.LastObservedTime.Time
		}
	}
	return kubernetesEvent{
		Type: event.Type, Reason: event.Reason, Message: cmp.Or(event.Message, event.Reason),
		Object: event.InvolvedObject.Kind + "/" + event.InvolvedObject.Name, Count: max(count, 1),
		FirstSeen: optionalTime(first), LastSeen: optionalTime(last),
	}
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return new(t.UTC())
}

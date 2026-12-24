package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	fieldManager    = "nanaki-agent"
	restartInterval = 2 * time.Second // between two looks at a restart
	// annotationKubectlRestart is what "kubectl rollout restart" and Argo CD use.
	annotationKubectlRestart = "kubectl.kubernetes.io/restartedAt"
)

// Labels that the Dragonfly operator gives to pods.
const (
	labelApp     = "app"
	labelAppName = "app.kubernetes.io/name"
	labelRole    = "role"
	roleMaster   = "master"
)

// restarter replaces all pods of an instance, one after the other (SPEC §11.8.1). It only asks
// for that. The Controller, the Dragonfly operator or Kubernetes does it.
type restarter struct {
	kubernetes client.Client
	interval   time.Duration
}

func newRestarter(kubernetes client.Client) *restarter {
	return &restarter{kubernetes: kubernetes, interval: restartInterval}
}

// restart is one restart. Its marker is the time of the request, which the new pods carry in
// an annotation.
type restart struct {
	kubernetes client.Client
	name       client.ObjectKey // of the resource
	uid        types.UID
	marker     string
}

// restartState is how far a restart has come.
type restartState struct {
	restarted, total int
	step             string // what the Controller is doing, if it says so
	isDone           bool
}

// String describes the state to the user.
func (s restartState) String() string {
	message := fmt.Sprintf("%d/%d pods restarted", s.restarted, s.total)
	if s.step != "" {
		message += ": " + s.step
	}
	return message
}

// restartMethod is how to restart a kind of instance.
type restartMethod interface {
	// request asks for the restart.
	request(ctx context.Context, restart restart) error
	// observe returns how far it has come.
	observe(ctx context.Context, restart restart) (restartState, error)
}

// execute implements executor.
func (r *restarter) execute(ctx context.Context, work work) (output, error) {
	started := time.Now()
	ref := work.command.GetTarget()
	name, _, err := resourceOf(ref)
	if err != nil {
		return output{}, err
	}
	var method restartMethod
	switch ref.GetKind() {
	case agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE:
		method = redisInstanceRestart{}
	case agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY:
		method = dragonflyRestart{}
	default:
		method = releaseRestart{}
	}
	request := restart{
		kubernetes: r.kubernetes, name: name, uid: types.UID(ref.GetUid()), marker: started.UTC().Format(time.RFC3339),
	}
	if err := method.request(ctx, request); err != nil {
		return output{}, err
	}
	state, err := r.wait(ctx, method, request, work)
	if err != nil {
		return output{}, err
	}
	return output{content: map[string]any{"podsRestarted": state.total, "durationSeconds": int(time.Since(started).Seconds())}}, nil
}

// wait returns when the restart is complete or will not be.
func (r *restarter) wait(ctx context.Context, method restartMethod, request restart, work work) (state restartState, err error) {
	last, err := follow(ctx, work, r.interval, func(ctx context.Context) (progress string, isDone bool, err error) {
		state, err = method.observe(ctx, request)
		return state.String(), state.isDone, err
	})
	if errors.Is(err, errTimeUp) {
		return state, newFailure(agentpb.CommandResult_ERROR_CODE_UNSPECIFIED,
			"The restart has taken too long, but it may still go on in the cluster. At last: %s", last)
	}
	return state, err
}

// read gets the resource and makes sure that it is the one that was meant.
func (r restart) read(ctx context.Context, into client.Object) error {
	return requireSame(ctx, r.kubernetes, r.name, r.uid, into)
}

// resourceOf returns the name of an instance's resource, and an empty object to read it into.
// The error is a rejection.
func resourceOf(ref *agentpb.InstanceRef) (name client.ObjectKey, empty client.Object, err error) {
	name = client.ObjectKey{Namespace: ref.GetNamespace(), Name: ref.GetName()}
	switch ref.GetKind() {
	case agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE:
		return name, &v1alpha1.RedisInstance{}, nil
	case agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY:
		return name, newDragonfly(), nil
	case agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE:
		name.Name = naming.RedisStatefulSet(ref.GetName())
		return name, &appsv1.StatefulSet{}, nil
	default:
		return name, nil, newRejection(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, "This version of the Agent does not know this kind of instance.")
	}
}

// requireSame reads a resource and makes sure that it is the one with the UID. A later one of
// the same name is another instance.
func requireSame(ctx context.Context, kubernetes client.Reader, name client.ObjectKey, uid types.UID, into client.Object) error {
	err := kubernetes.Get(ctx, name, into)
	if client.IgnoreNotFound(err) != nil {
		return err
	}
	if err != nil || into.GetUID() != uid {
		return newFailure(agentpb.CommandResult_ERROR_CODE_NOT_FOUND, "The instance does not exist any more.")
	}
	return nil
}

// patch merges a change into the resource.
func (r restart) patch(ctx context.Context, resource client.Object, change map[string]any) error {
	document, err := json.Marshal(change)
	if err != nil {
		return err
	}
	if err := r.kubernetes.Patch(ctx, resource, client.RawPatch(types.MergePatchType, document), client.FieldOwner(fieldManager)); err != nil {
		return newKubernetesFailure(err)
	}
	return nil
}

// require returns a failure if somebody has changed the request. The pods would then never
// carry the marker.
func (r restart) require(marker string) error {
	if marker != r.marker {
		return newFailure(agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR,
			"Something else has changed or removed the request to restart. Some pods may have been restarted.")
	}
	return nil
}

// countPods returns how many pods with the labels are ready and carry the marker.
func (r restart) countPods(ctx context.Context, labels client.MatchingLabels, annotation string) (restarted int, err error) {
	pods := &corev1.PodList{}
	if err := r.kubernetes.List(ctx, pods, client.InNamespace(r.name.Namespace), labels); err != nil {
		return 0, err
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.Annotations[annotation] == r.marker && pod.DeletionTimestamp.IsZero() && isReady(pod) {
			restarted++
		}
	}
	return restarted, nil
}

func isReady(pod *corev1.Pod) bool {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			return condition.Status == corev1.ConditionTrue
		}
	}
	return false
}

// redisInstanceRestart leaves the work to the Controller.
type redisInstanceRestart struct{}

func (redisInstanceRestart) request(ctx context.Context, restart restart) error {
	resource := &v1alpha1.RedisInstance{}
	if err := restart.read(ctx, resource); err != nil {
		return newKubernetesFailure(err)
	}
	return restart.patch(ctx, resource, map[string]any{
		"metadata": map[string]any{"annotations": map[string]string{naming.AnnotationRestartRequestedAt: restart.marker}},
	})
}

func (redisInstanceRestart) observe(ctx context.Context, restart restart) (restartState, error) {
	resource := &v1alpha1.RedisInstance{}
	if err := restart.read(ctx, resource); err != nil {
		return restartState{}, err
	}
	if err := restart.require(resource.Annotations[naming.AnnotationRestartRequestedAt]); err != nil {
		return restartState{}, err
	}
	labels := client.MatchingLabels{naming.LabelInstance: restart.name.Name, naming.LabelComponent: naming.ComponentRedis}
	restarted, err := restart.countPods(ctx, labels, naming.AnnotationRestartedAt)
	state := restartState{
		restarted: restarted, total: int(resource.Spec.Replicas), isDone: resource.Status.ObservedRestartRequest == restart.marker,
	}
	if rollout := resource.Status.Rollout; rollout != nil && !state.isDone {
		state.step = rollout.Step
	}
	return state, err
}

// dragonflyRestart leaves the work to the Dragonfly operator, which also moves the master.
type dragonflyRestart struct{}

func (dragonflyRestart) request(ctx context.Context, restart restart) error {
	resource := newDragonfly()
	if err := restart.read(ctx, resource); err != nil {
		return newKubernetesFailure(err)
	}
	return restart.patch(ctx, resource, map[string]any{"spec": map[string]any{
		"podMetadata": map[string]any{"annotations": map[string]string{naming.AnnotationRestartedAt: restart.marker}},
	}})
}

func (dragonflyRestart) observe(ctx context.Context, restart restart) (restartState, error) {
	resource := newDragonfly()
	if err := restart.read(ctx, resource); err != nil {
		return restartState{}, err
	}
	dragonfly, err := foreignapi.FromUnstructured[foreignapi.Dragonfly](resource)
	if err != nil {
		return restartState{}, err
	}
	marker := ""
	if metadata := dragonfly.Spec.PodMetadata; metadata != nil {
		marker = metadata.Annotations[naming.AnnotationRestartedAt]
	}
	if err := restart.require(marker); err != nil {
		return restartState{}, err
	}
	labels := client.MatchingLabels{labelApp: restart.name.Name, labelAppName: "dragonfly"}
	restarted, err := restart.countPods(ctx, labels, naming.AnnotationRestartedAt)
	state := restartState{restarted: restarted, total: int(dragonfly.Spec.Replicas)}
	phase := dragonfly.Status.Phase
	state.isDone = restarted == state.total && (phase == foreignapi.DragonflyPhaseReady || phase == foreignapi.DragonflyPhaseReadyLegacy)
	return state, err
}

func newDragonfly() *unstructured.Unstructured {
	resource := &unstructured.Unstructured{}
	resource.SetGroupVersionKind(foreignapi.DragonflyGVK)
	return resource
}

// releaseRestart restarts a release of the redis-ha chart like "kubectl rollout restart".
type releaseRestart struct{}

func (releaseRestart) request(ctx context.Context, restart restart) error {
	statefulSet := &appsv1.StatefulSet{}
	if err := restart.read(ctx, statefulSet); err != nil {
		return newKubernetesFailure(err)
	}
	strategy := statefulSet.Spec.UpdateStrategy
	if strategy.Type == appsv1.OnDeleteStatefulSetStrategyType {
		return newRejection(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED,
			"The StatefulSet has the update strategy OnDelete, so that Kubernetes does not replace its pods.")
	}
	if rolling := strategy.RollingUpdate; rolling != nil && rolling.Partition != nil && *rolling.Partition > 0 {
		return newRejection(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED,
			"The StatefulSet has an update strategy with a partition, so that Kubernetes does not replace all of its pods.")
	}
	return restart.patch(ctx, statefulSet, map[string]any{"spec": map[string]any{"template": map[string]any{
		"metadata": map[string]any{"annotations": map[string]string{annotationKubectlRestart: restart.marker}},
	}}})
}

func (releaseRestart) observe(ctx context.Context, restart restart) (restartState, error) {
	statefulSet := &appsv1.StatefulSet{}
	if err := restart.read(ctx, statefulSet); err != nil {
		return restartState{}, err
	}
	if err := restart.require(statefulSet.Spec.Template.Annotations[annotationKubectlRestart]); err != nil {
		return restartState{}, err
	}
	labels := client.MatchingLabels(statefulSet.Spec.Template.Labels)
	restarted, err := restart.countPods(ctx, labels, annotationKubectlRestart)
	total := 1 // the default of Kubernetes
	if statefulSet.Spec.Replicas != nil {
		total = int(*statefulSet.Spec.Replicas)
	}
	return restartState{restarted: restarted, total: total, isDone: restarted == total && isRolledOut(statefulSet, total)}, err
}

// isRolledOut reports whether all pods have the newest template. Until Kubernetes has seen that
// template, the status still speaks of the one before.
func isRolledOut(statefulSet *appsv1.StatefulSet, replicas int) bool {
	status := statefulSet.Status
	return status.ObservedGeneration >= statefulSet.Generation && int(status.UpdatedReplicas) == replicas &&
		int(status.ReadyReplicas) == replicas && status.CurrentRevision == status.UpdateRevision
}

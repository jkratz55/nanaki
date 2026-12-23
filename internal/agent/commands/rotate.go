package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	rotationInterval = 2 * time.Second // between two looks at a rotation
	// reasonKeyVaultDisabled is the reason of the condition KeyVaultSynced if the Controller
	// is not to use Key Vault at all.
	reasonKeyVaultDisabled = "Disabled"
)

// credentialEngines are the engines of the kinds of instances whose password Nanaki manages.
var credentialEngines = map[agentpb.ResourceKind]instancespec.Engine{
	agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE: instancespec.EngineRedis,
	agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY:      instancespec.EngineDragonfly,
}

// rotator replaces the password of an instance (SPEC §11.8.5). It only asks for that. The
// Controller does it.
type rotator struct {
	kubernetes client.Client
	interval   time.Duration
}

func newRotator(kubernetes client.Client) *rotator {
	return &rotator{kubernetes: kubernetes, interval: rotationInterval}
}

// execute implements executor.
func (r *rotator) execute(ctx context.Context, work work) (output, error) {
	credential, err := r.find(ctx, work.command.GetTarget())
	if err != nil {
		return output{}, err
	}
	// Two requests must never look the same, or the Controller would ignore the second.
	request := rotation{kubernetes: r.kubernetes, uid: credential.UID, marker: time.Now().UTC().Format(time.RFC3339Nano)}
	change, err := json.Marshal(map[string]any{
		"metadata": map[string]any{"annotations": map[string]string{naming.AnnotationRotateRequestedAt: request.marker}},
	})
	if err != nil {
		return output{}, err
	}
	if err := r.kubernetes.Patch(ctx, credential, client.RawPatch(types.MergePatchType, change), client.FieldOwner(fieldManager)); err != nil {
		return output{}, newKubernetesFailure(err)
	}
	request.name = client.ObjectKeyFromObject(credential)
	var state rotationState
	_, err = follow(ctx, work, r.interval, func(ctx context.Context) (progress string, isDone bool, err error) {
		seen, err := request.observe(ctx)
		if err == nil {
			state = seen
		}
		return state.String(), state.step == rotationDone, err
	})
	if errors.Is(err, errTimeUp) {
		return output{}, state.explainDelay()
	}
	if err != nil {
		return output{}, err
	}
	return output{content: state.result()}, nil
}

// find returns the credential of an instance.
func (r *rotator) find(ctx context.Context, ref *agentpb.InstanceRef) (*v1alpha1.InstanceCredential, error) {
	unmanaged := newRejection(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, "Nanaki does not manage the password of this instance.")
	engine, ok := credentialEngines[ref.GetKind()]
	if !ok {
		return nil, unmanaged
	}
	credential := &v1alpha1.InstanceCredential{}
	err := r.kubernetes.Get(ctx, client.ObjectKey{Namespace: ref.GetNamespace(), Name: ref.GetName()}, credential)
	if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
		return nil, unmanaged
	}
	if err != nil {
		return nil, newKubernetesFailure(err)
	}
	// Redis and Dragonfly instances can have the same name.
	if credential.Spec.Engine != string(engine) || credential.Spec.InstanceName != ref.GetName() || !credential.DeletionTimestamp.IsZero() {
		return nil, unmanaged
	}
	return credential, nil
}

// rotation is one request for a new password. Its marker is the time of the request.
type rotation struct {
	kubernetes client.Client
	name       client.ObjectKey // of the credential
	uid        types.UID
	marker     string
}

// observe returns how far the rotation has come.
func (r rotation) observe(ctx context.Context) (rotationState, error) {
	credential := &v1alpha1.InstanceCredential{}
	err := r.kubernetes.Get(ctx, r.name, credential)
	if client.IgnoreNotFound(err) != nil {
		return rotationState{}, err
	}
	if err != nil || credential.UID != r.uid {
		return rotationState{}, newFailure(agentpb.CommandResult_ERROR_CODE_NOT_FOUND, "The instance does not exist any more.")
	}
	// An earlier rotation may still be going on. Its password is not the one asked for.
	isObserved := credential.Status.ObservedRotationRequest == r.marker
	if !isObserved && credential.Annotations[naming.AnnotationRotateRequestedAt] != r.marker {
		return rotationState{}, newFailure(agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR,
			"Something else has changed or removed the request for a new password. Look at the version of the password.")
	}
	return newRotationState(credential, isObserved), nil
}

// rotationStep is a step of a rotation, as the user sees it.
type rotationStep int

const (
	rotationRequested  rotationStep = iota
	rotationApplying                // there is a new password, and the servers are learning it
	rotationPublishing              // the instance uses it, but Key Vault does not hold it yet
	rotationDone
)

// rotationState is how far a rotation has come.
type rotationState struct {
	step             rotationStep
	reason           string // why it does not go on, if the Controller says so
	version          int64
	finalizeAfter    *metav1.Time // when the previous password stops working; nil if it has
	isKeyVaultSynced bool
}

// newRotationState describes a credential. isObserved says that the Controller has seen the
// request.
func newRotationState(credential *v1alpha1.InstanceCredential, isObserved bool) rotationState {
	status := credential.Status
	state := rotationState{step: rotationDone, version: status.AcceptedVersion}
	phase := v1alpha1.RotationPhase("")
	if status.Rotation != nil {
		phase, state.finalizeAfter = status.Rotation.Phase, status.Rotation.FinalizeAfter
	}
	reasonOf := func(name string) (reason, message string) {
		condition := meta.FindStatusCondition(status.Conditions, name)
		if condition == nil || condition.Status == metav1.ConditionTrue {
			return "", ""
		}
		return condition.Reason, condition.Message
	}
	switch {
	case !isObserved:
		state.step = rotationRequested
		_, state.reason = reasonOf(v1alpha1.ConditionApplied)
	case phase == v1alpha1.RotationApplying || status.AcceptedVersion < status.PasswordVersion:
		state.step = rotationApplying
		_, state.reason = reasonOf(v1alpha1.ConditionApplied)
	case credential.Spec.KeyVault != nil:
		state.isKeyVaultSynced = meta.IsStatusConditionTrue(status.Conditions, v1alpha1.ConditionKeyVaultSynced)
		reason, message := reasonOf(v1alpha1.ConditionKeyVaultSynced)
		if !state.isKeyVaultSynced && reason != reasonKeyVaultDisabled {
			state.step, state.reason = rotationPublishing, message
		}
	}
	return state
}

// String describes the state to the user.
func (s rotationState) String() string {
	message := map[rotationStep]string{
		rotationRequested:  "waiting for the Controller",
		rotationApplying:   "the servers are learning the new password",
		rotationPublishing: "the new password works, but Key Vault does not hold it yet",
		rotationDone:       fmt.Sprintf("the instance uses version %d of the password", s.version),
	}[s.step]
	if s.reason != "" {
		message += ": " + s.reason
	}
	return message
}

// explainDelay says what happens to a rotation that has taken too long.
func (s rotationState) explainDelay() *failure {
	message := "The rotation has taken too long, but it goes on in the cluster. At last: "
	if s.step == rotationRequested {
		message = "The instance could not get a new password in time. It will get one as soon as that is possible. At last: "
	}
	return newFailure(agentpb.CommandResult_ERROR_CODE_UNSPECIFIED, "%s%s", message, s)
}

// result returns what the Portal shows.
func (s rotationState) result() map[string]any {
	result := map[string]any{"passwordVersion": s.version, "finalizeAfter": nil, "keyVaultSynced": s.isKeyVaultSynced}
	if s.finalizeAfter != nil {
		result["finalizeAfter"] = s.finalizeAfter.UTC().Format(time.RFC3339)
	}
	return result
}

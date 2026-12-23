package commands

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/jkratz55/nanaki/api/openapi"
	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	redisInstance = agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE
	dragonflyKind = agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY
)

// rotationTest is a rotation in which the test plays the part of the Controller. It must be
// made in a synctest bubble.
type rotationTest struct {
	client.Client
	credential *v1alpha1.InstanceCredential
	progress   []string
	result     output
	err        error
	isOver     bool
	isAway     atomic.Bool // the API server, for the command
}

func newTestCredential() *v1alpha1.InstanceCredential {
	return &v1alpha1.InstanceCredential{
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "orders", UID: "u"},
		Spec:       v1alpha1.InstanceCredentialSpec{Engine: "redis", InstanceName: "orders"},
		Status: v1alpha1.InstanceCredentialStatus{
			PasswordVersion: 4, AcceptedVersion: 4, FinalizedVersion: 4, ObservedRotationRequest: "earlier",
		},
	}
}

func newRotationClient(objects ...client.Object) client.WithWatch {
	return fake.NewClientBuilder().WithScheme(inventory.NewScheme()).WithObjects(objects...).WithStatusSubresource(&v1alpha1.InstanceCredential{}).Build()
}

// begin asks for a rotation, for which there are ten minutes.
func (r *rotationTest) begin(t *testing.T) (marker string) {
	t.Helper()
	stored := newRotationClient(r.credential)
	r.Client = stored
	commandClient := interceptor.NewClient(stored, interceptor.Funcs{
		Get: func(ctx context.Context, next client.WithWatch, key client.ObjectKey, object client.Object, options ...client.GetOption) error {
			if r.isAway.Load() {
				return errors.New("away")
			}
			return next.Get(ctx, key, object, options...)
		},
	})
	time.Sleep(time.Microsecond) // Two requests within a second must not look the same.
	go func() {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
		defer cancel()
		r.result, r.err = newRotator(commandClient).execute(ctx, work{
			command: &agentpb.Command{Target: newRotationTarget(redisInstance)}, logger: zap.NewNop(),
			report: func(progress string) { r.progress = append(r.progress, progress) },
		})
		r.isOver = true
	}()
	synctest.Wait()
	require.NoError(t, r.Get(t.Context(), client.ObjectKeyFromObject(r.credential), r.credential))
	marker = r.credential.Annotations["nanaki.jkratz55.github.io/rotate-requested-at"]
	at, err := time.Parse(time.RFC3339, marker)
	require.NoError(t, err)
	require.True(t, at.Equal(time.Now()), marker)
	return marker
}

func newRotationTarget(kind agentpb.ResourceKind) *agentpb.InstanceRef {
	return &agentpb.InstanceRef{Kind: kind, Namespace: "redis", Name: "orders"}
}

// status changes what the Controller says and lets the command notice.
func (r *rotationTest) status(t *testing.T, change func(status *v1alpha1.InstanceCredentialStatus)) {
	t.Helper()
	change(&r.credential.Status)
	require.NoError(t, r.Status().Update(t.Context(), r.credential))
	time.Sleep(rotationInterval)
	synctest.Wait()
}

// takeProgress returns what was reported since the last call.
func (r *rotationTest) takeProgress() []string {
	defer func() { r.progress = nil }()
	return r.progress
}

func condition(name string, status metav1.ConditionStatus, reason, message string) metav1.Condition {
	return metav1.Condition{Type: name, Status: status, Reason: reason, Message: message}
}

func TestRotator_Execute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &rotationTest{credential: newTestCredential()}
		r.credential.Spec.KeyVault = &v1alpha1.KeyVaultSpec{}
		marker := r.begin(t)
		assert.Equal(t, []string{"waiting for the Controller"}, r.takeProgress())
		r.status(t, func(s *v1alpha1.InstanceCredentialStatus) {
			meta.SetStatusCondition(&s.Conditions, condition("Applied", "False", "WaitingForInstance", "the instance is paused"))
		})
		assert.Equal(t, []string{"waiting for the Controller: the instance is paused"}, r.takeProgress())

		// The password of a rotation that was already going on is not the one asked for.
		r.status(t, func(s *v1alpha1.InstanceCredentialStatus) {
			s.PasswordVersion, s.AcceptedVersion = 5, 5
			meta.SetStatusCondition(&s.Conditions, condition("Applied", "True", "Applied", ""))
			meta.SetStatusCondition(&s.Conditions, condition("KeyVaultSynced", "True", "Synced", ""))
		})
		require.False(t, r.isOver)
		r.takeProgress()
		r.status(t, func(s *v1alpha1.InstanceCredentialStatus) {
			s.ObservedRotationRequest, s.Rotation = marker, &v1alpha1.RotationStatus{Phase: v1alpha1.RotationApplying}
			meta.SetStatusCondition(&s.Conditions, condition("Applied", "False", "PartiallyApplied", "orders-server-2 does not answer"))
		})
		require.False(t, r.isOver)
		finalizeAfter := metav1.NewTime(time.Now().Add(24 * time.Hour))
		r.status(t, func(s *v1alpha1.InstanceCredentialStatus) {
			s.PasswordVersion, s.AcceptedVersion = 6, 6
			s.Rotation = &v1alpha1.RotationStatus{Phase: v1alpha1.RotationDualPassword, FinalizeAfter: &finalizeAfter}
			meta.SetStatusCondition(&s.Conditions, condition("Applied", "True", "Applied", ""))
			meta.SetStatusCondition(&s.Conditions, condition("KeyVaultSynced", "False", "Pending", "the vault is away"))
		})
		require.False(t, r.isOver)
		r.status(t, func(s *v1alpha1.InstanceCredentialStatus) {
			meta.SetStatusCondition(&s.Conditions, condition("KeyVaultSynced", "True", "Synced", ""))
		})
		require.True(t, r.isOver)
		require.NoError(t, r.err)
		assert.Equal(t, []string{
			"the servers are learning the new password: orders-server-2 does not answer",
			"the new password works, but Key Vault does not hold it yet: the vault is away",
			"the instance uses version 6 of the password",
		}, r.progress)
		assert.Equal(t, map[string]any{
			"passwordVersion": int64(6), "finalizeAfter": finalizeAfter.UTC().Format(time.RFC3339), "keyVaultSynced": true,
		}, r.result.content)
		document, err := openapi.Document()
		require.NoError(t, err)
		sent := newResult(r.result, nil, false).GetResult().AsMap()
		require.NoError(t, document.Components.Schemas["OperationResult"].Value.VisitJSON(sent))
	})
}

func TestRotator_Execute_SaysWhatBecomesOfASlowRotation(t *testing.T) {
	for want, isObserved := range map[string]bool{"It will get one as soon as": false, "but it goes on": true} {
		synctest.Test(t, func(t *testing.T) {
			r := &rotationTest{credential: newTestCredential()}
			marker := r.begin(t)
			r.status(t, func(s *v1alpha1.InstanceCredentialStatus) {
				if isObserved {
					s.ObservedRotationRequest, s.Rotation = marker, &v1alpha1.RotationStatus{Phase: v1alpha1.RotationApplying}
				}
				meta.SetStatusCondition(&s.Conditions, condition("Applied", "False", "x", "because"))
			})
			r.isAway.Store(true) // What was seen last still counts.
			time.Sleep(10 * time.Minute)
			synctest.Wait()
			require.True(t, r.isOver)
			require.ErrorContains(t, r.err, want)
			assert.ErrorContains(t, r.err, ": because")
		})
	}
}

func TestRotator_Execute_NoticesWhenItsRequestIsGone(t *testing.T) {
	t.Run("replaced", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := &rotationTest{credential: newTestCredential()}
			r.begin(t)
			r.credential.Annotations[naming.AnnotationRotateRequestedAt] = "later"
			require.NoError(t, r.Update(t.Context(), r.credential))
			time.Sleep(rotationInterval)
			synctest.Wait()
			assert.Equal(t, agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, codeOf(t, r.err))
		})
	})
	t.Run("instance deleted", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := &rotationTest{credential: newTestCredential()}
			r.begin(t)
			require.NoError(t, r.Delete(t.Context(), r.credential))
			time.Sleep(rotationInterval)
			synctest.Wait()
			assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NOT_FOUND, codeOf(t, r.err))
		})
	})
	t.Run("instance created again", func(t *testing.T) {
		request := rotation{kubernetes: newRotationClient(newTestCredential()), name: client.ObjectKey{Namespace: "redis", Name: "orders"}, uid: "earlier"}
		_, err := request.observe(t.Context())
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NOT_FOUND, codeOf(t, err))
	})
}

func TestRotator_Find_OnlyWhatNanakiManages(t *testing.T) {
	find := func(kind agentpb.ResourceKind, kubernetes client.Client) error {
		_, err := newRotator(kubernetes).find(t.Context(), newRotationTarget(kind))
		return err
	}
	require.NoError(t, find(redisInstance, newRotationClient(newTestCredential())))
	other, deleted := newTestCredential(), newTestCredential()
	other.Spec.InstanceName = "payments"
	deleted.Finalizers, deleted.DeletionTimestamp = []string{"x/y"}, &metav1.Time{Time: time.Now()}
	failing := func(err error) client.Client {
		return interceptor.NewClient(newRotationClient(), interceptor.Funcs{
			Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return err
			},
		})
	}
	for name, err := range map[string]error{
		"release":     find(agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, newRotationClient(newTestCredential())),
		"dragonfly":   find(dragonflyKind, newRotationClient(newTestCredential())),
		"nothing":     find(redisInstance, newRotationClient()),
		"other name":  find(redisInstance, newRotationClient(other)),
		"deleted":     find(redisInstance, newRotationClient(deleted)),
		"unknown API": find(dragonflyKind, failing(&meta.NoKindMatchError{GroupKind: schema.GroupKind{Kind: "x"}})),
	} {
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, codeOf(t, err), name)
	}
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, codeOf(t, find(redisInstance, failing(errors.New("away")))))
}

func TestNewRotationState(t *testing.T) {
	vault := func(status metav1.ConditionStatus, reason string) *v1alpha1.InstanceCredential {
		credential := newTestCredential()
		credential.Spec.KeyVault = &v1alpha1.KeyVaultSpec{}
		credential.Status.Conditions = []metav1.Condition{condition("KeyVaultSynced", status, reason, "m")}
		return credential
	}
	unknown, behind := vault("True", ""), newTestCredential()
	unknown.Status.Conditions = nil
	behind.Status.PasswordVersion++
	for name, test := range map[string]struct {
		credential *v1alpha1.InstanceCredential
		want       rotationState
	}{
		"without Key Vault":            {newTestCredential(), rotationState{step: rotationDone, version: 4}},
		"published":                    {vault("True", "Synced"), rotationState{step: rotationDone, version: 4, isKeyVaultSynced: true}},
		"not published":                {vault("False", "Pending"), rotationState{step: rotationPublishing, version: 4, reason: "m"}},
		"nobody has looked":            {unknown, rotationState{step: rotationPublishing, version: 4}},
		"never going to be published":  {vault("False", "Disabled"), rotationState{step: rotationDone, version: 4}},
		"not accepted by every server": {behind, rotationState{step: rotationApplying, version: 4}},
	} {
		assert.Equal(t, test.want, newRotationState(test.credential, true), name)
	}
	assert.Nil(t, rotationState{}.result()["finalizeAfter"])
}

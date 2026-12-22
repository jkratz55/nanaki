package volume

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

type expanderFixture struct {
	kube     client.Client
	expander *Expander
	instance *v1alpha1.RedisInstance
	events   chan string
}

// newExpanderFixture has an instance that wants 4Gi and volumes of 2Gi.
func newExpanderFixture(t *testing.T, canExpand bool, functions interceptor.Funcs) *expanderFixture {
	t.Helper()
	instance := redistest.NewInstance(func(i *v1alpha1.RedisInstance) { i.Spec.Persistence.Size = resource.MustParse("4Gi") })
	objects := []client.Object{&storagev1.StorageClass{
		ObjectMeta: metav1.ObjectMeta{Name: instance.Spec.Persistence.StorageClassName}, AllowVolumeExpansion: &canExpand,
	}}
	for ordinal := range 3 {
		objects = append(objects, &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Namespace: instance.Namespace, Name: naming.RedisDataVolumeClaim(instance.Name, ordinal)},
			Spec: corev1.PersistentVolumeClaimSpec{Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("2Gi")},
			}},
			Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
		})
	}
	kube := fake.NewClientBuilder().WithObjects(objects...).WithInterceptorFuncs(functions).Build()
	recorder := events.NewFakeRecorder(10)
	return &expanderFixture{
		kube: kube, instance: instance, events: recorder.Events, expander: NewExpander(kube, kube, recorder, zaptest.NewLogger(t)),
	}
}

func (f *expanderFixture) claims(t *testing.T) []corev1.PersistentVolumeClaim {
	t.Helper()
	list := &corev1.PersistentVolumeClaimList{}
	require.NoError(t, f.kube.List(t.Context(), list))
	return list.Items
}

func (f *expanderFixture) sizes(t *testing.T) []string {
	t.Helper()
	var sizes []string
	for _, claim := range f.claims(t) {
		sizes = append(sizes, Requested(claim).String())
	}
	return sizes
}

func requireRefusal(t *testing.T, err error) *Refusal {
	t.Helper()
	refusal, ok := errors.AsType[*Refusal](err)
	require.True(t, ok, "%v", err)
	return refusal
}

func TestExpander_Grow(t *testing.T) {
	f := newExpanderFixture(t, true, interceptor.Funcs{})
	require.NoError(t, f.expander.Grow(t.Context(), f.instance, f.claims(t)))
	assert.Equal(t, []string{"4Gi", "4Gi", "4Gi"}, f.sizes(t))
	assert.Equal(t, "Normal VolumeExpansionStarted growing 3 volumes to 4Gi", <-f.events)

	require.NoError(t, f.expander.Grow(t.Context(), f.instance, f.claims(t)))
	assert.Empty(t, f.events, "nothing to do")

	f.instance.Spec.Persistence.Size = resource.MustParse("1Gi")
	require.NoError(t, f.expander.Grow(t.Context(), f.instance, f.claims(t)))
	assert.Equal(t, []string{"4Gi", "4Gi", "4Gi"}, f.sizes(t), "volumes cannot shrink")
}

func TestExpander_Grow_NotSupported(t *testing.T) {
	f := newExpanderFixture(t, false, interceptor.Funcs{})
	assert.Equal(t, ReasonNotSupported, requireRefusal(t, f.expander.Grow(t.Context(), f.instance, f.claims(t))).Reason)
	assert.Equal(t, []string{"2Gi", "2Gi", "2Gi"}, f.sizes(t))

	f.instance.Spec.Persistence.StorageClassName = "gone"
	assert.Contains(t, requireRefusal(t, f.expander.Grow(t.Context(), f.instance, f.claims(t))).Message, "does not exist")
}

func TestExpander_Grow_WaitsForAVolume(t *testing.T) {
	f := newExpanderFixture(t, true, interceptor.Funcs{})
	claims := f.claims(t)
	claims[0].Status.Phase = corev1.ClaimPending
	assert.Equal(t, "Pending", requireRefusal(t, f.expander.Grow(t.Context(), f.instance, claims)).Reason)
}

func TestExpander_Grow_Errors(t *testing.T) {
	var result error
	f := newExpanderFixture(t, true, interceptor.Funcs{
		Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
			return result
		},
	})
	result = apierrors.NewForbidden(schema.GroupResource{Resource: "persistentvolumeclaims"}, "data", errors.New("exceeded quota"))
	refusal := requireRefusal(t, f.expander.Grow(t.Context(), f.instance, f.claims(t)))
	assert.Equal(t, ReasonRefused, refusal.Reason)
	assert.Contains(t, refusal.Message, "exceeded quota")

	result = errors.New("the connection broke")
	err := f.expander.Grow(t.Context(), f.instance, f.claims(t))
	require.ErrorContains(t, err, "the connection broke")
	_, isRefusal := errors.AsType[*Refusal](err)
	assert.False(t, isRefusal, "trying again may help")
}

func TestExpander_Release(t *testing.T) {
	var propagation metav1.DeletionPropagation
	f := newExpanderFixture(t, true, interceptor.Funcs{
		Delete: func(ctx context.Context, kube client.WithWatch, object client.Object, options ...client.DeleteOption) error {
			propagation = *(&client.DeleteOptions{}).ApplyOptions(options).PropagationPolicy
			return kube.Delete(ctx, object)
		},
	})
	statefulSet := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: f.instance.Namespace, Name: "orders-cache-server"}}
	require.NoError(t, f.kube.Create(t.Context(), statefulSet))
	require.NoError(t, f.expander.Release(t.Context(), statefulSet))
	assert.Equal(t, metav1.DeletePropagationOrphan, propagation, "the pods must survive")
	require.NoError(t, f.expander.Release(t.Context(), statefulSet), "it is already gone")
}

func TestExpander_Release_GivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newExpanderFixture(t, true, interceptor.Funcs{
			Delete: func(context.Context, client.WithWatch, client.Object, ...client.DeleteOption) error { return nil },
		})
		statefulSet := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: f.instance.Namespace, Name: "orders-cache-server"}}
		require.NoError(t, f.kube.Create(t.Context(), statefulSet))
		require.ErrorContains(t, f.expander.Release(t.Context(), statefulSet), "still exists after 30s")
	})
}

func TestEffectiveSize(t *testing.T) {
	assert.Nil(t, EffectiveSize(nil))
	statefulSet := &appsv1.StatefulSet{}
	assert.Nil(t, EffectiveSize(statefulSet))
	claim := corev1.PersistentVolumeClaim{}
	claim.Spec.Resources.Requests = corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("2Gi")}
	statefulSet.Spec.VolumeClaimTemplates = []corev1.PersistentVolumeClaim{claim}
	assert.Equal(t, "2Gi", EffectiveSize(statefulSet).String())
}

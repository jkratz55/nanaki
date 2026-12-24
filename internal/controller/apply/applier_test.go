package apply

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

const owner types.UID = "0195f2c4-79ff-7d21-8a44-51b7e0c3d210"

func configMap(name, value string, controller types.UID) *unstructured.Unstructured {
	object := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"namespace": "default", "name": name},
		"data":     map[string]any{"key": value},
	}}
	object.SetOwnerReferences([]metav1.OwnerReference{{
		APIVersion: "example.com/v1", Kind: "Owner", Name: "owner", UID: controller, Controller: new(true),
	}})
	return object
}

func TestApplier(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	kube := kubetest.Start(t, scheme)
	applier := NewApplier(kube, "test")
	read := func(name string) (*corev1.ConfigMap, error) {
		result := &corev1.ConfigMap{}
		return result, kube.Get(t.Context(), client.ObjectKey{Namespace: "default", Name: name}, result)
	}

	t.Run("undoes manual changes but keeps additions", func(t *testing.T) {
		desired := configMap("drift", "desired", owner)
		require.NoError(t, applier.Apply(t.Context(), []*unstructured.Unstructured{desired}))
		assert.Empty(t, desired.GetUID(), "the input is not changed")
		stored, err := read("drift")
		require.NoError(t, err)
		stored.Data = map[string]string{"key": "manual", "other": "kept"}
		require.NoError(t, kube.Update(t.Context(), stored))

		require.NoError(t, applier.Apply(t.Context(), []*unstructured.Unstructured{desired}))
		stored, err = read("drift")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"key": "desired", "other": "kept"}, stored.Data)
	})
	t.Run("stops at the first failure and names the object", func(t *testing.T) {
		invalid := configMap("Not_A_Name", "x", owner)
		err := applier.Apply(t.Context(), []*unstructured.Unstructured{invalid, configMap("later", "x", owner)})
		require.ErrorContains(t, err, "apply ConfigMap Not_A_Name")
		_, err = read("later")
		assert.True(t, apierrors.IsNotFound(err))
	})
	t.Run("takes nothing over", func(t *testing.T) {
		helm := configMap("release", "helm", owner)
		helm.SetOwnerReferences(nil)
		require.NoError(t, kube.Create(t.Context(), helm))
		require.NoError(t, kube.Create(t.Context(), configMap("other-owner", "other", "another")))
		for name, want := range map[string]string{
			"release":     "ConfigMap release exists already, and it does not belong to this instance",
			"other-owner": "ConfigMap other-owner exists already, and it belongs to the Owner owner",
		} {
			err := applier.Apply(t.Context(), []*unstructured.Unstructured{configMap("before-"+name, "x", owner), configMap(name, "x", owner)})
			_, isForeign := errors.AsType[*OwnedByOther](err)
			assert.True(t, isForeign)
			require.EqualError(t, err, want)
			_, err = read("before-" + name)
			assert.True(t, apierrors.IsNotFound(err), "nothing is applied at all")
		}
		stored, err := read("release")
		require.NoError(t, err)
		assert.Equal(t, "helm", stored.Data["key"])

		unowned := configMap("unowned", "x", owner)
		unowned.SetOwnerReferences(nil)
		assert.NoError(t, applier.Apply(t.Context(), []*unstructured.Unstructured{unowned}), "devsync applies what belongs to nobody")
	})
	t.Run("prunes only what the owner controls", func(t *testing.T) {
		require.NoError(t, applier.Apply(t.Context(), []*unstructured.Unstructured{
			configMap("mine", "x", owner), configMap("theirs", "x", "another"),
		}))
		require.NoError(t, applier.Prune(t.Context(), "default", owner, []Reference{
			{Kind: "ConfigMap", Name: "mine"}, {Kind: "ConfigMap", Name: "theirs"}, {Kind: "ConfigMap", Name: "gone"},
			{Group: "uninstalled.example.com", Kind: "Widget", Name: "x"},
		}))
		_, err := read("mine")
		assert.True(t, apierrors.IsNotFound(err))
		_, err = read("theirs")
		assert.NoError(t, err)
	})
}

func TestPosition_PutsPodsAfterWhatTheyNeed(t *testing.T) {
	for _, kind := range []string{"ServiceAccount", "ConfigMap", "Secret", "Service", "NetworkPolicy"} {
		assert.Less(t, position(kind), position("StatefulSet"), kind)
		assert.Less(t, position(kind), position("Deployment"), kind)
	}
	assert.Greater(t, position("Widget"), position("ServiceMonitor"))
}

package chart

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

func fromYAML(t *testing.T, text string) *unstructured.Unstructured {
	t.Helper()
	object := &unstructured.Unstructured{}
	require.NoError(t, yaml.Unmarshal([]byte(text), &object.Object))
	return object
}

func TestCheckKinds_RefusesWhatNobodyConsidered(t *testing.T) {
	assert.NoError(t, checkKinds([]*unstructured.Unstructured{fromYAML(t, "kind: Service")}))
	err := checkKinds([]*unstructured.Unstructured{fromYAML(t, "{kind: Role, metadata: {name: orders-cache}}")})
	assert.ErrorContains(t, err, "unexpected Role named orders-cache")
}

func TestNormalise_RemovesOnlyWhatIsEmpty(t *testing.T) {
	object := fromYAML(t, `
metadata: {annotations: null, labels: {}}
spec:
  nested: {deeper: {empty: null}}
  text: ""
  zero: 0
  off: false
  volumes:
  - {name: data, emptyDir: {}}
  - {name: broken, emptyDir: null}
  - {}
`)
	normalise(object)
	assert.Equal(t, fromYAML(t, `
spec:
  text: ""
  zero: 0
  off: false
  volumes:
  - {name: data, emptyDir: {}}
  - {name: broken}
  - {}
`).Object, object.Object)
}

func TestLabelPods_KeepsNumericCodesAsText(t *testing.T) {
	instance := redistest.NewInstance(func(i *v1alpha1.RedisInstance) {
		i.Labels = map[string]string{naming.LabelTeam: "1e3", naming.LabelCostCenter: "4411"}
	})
	workloads := []*unstructured.Unstructured{fromYAML(t, "kind: StatefulSet"), fromYAML(t, "kind: Deployment")}
	require.NoError(t, labelPods(workloads, instance))
	for i, component := range []string{naming.ComponentRedis, naming.ComponentProxy} {
		labels, _, err := unstructured.NestedStringMap(workloads[i].Object, "spec", "template", "metadata", "labels")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			naming.LabelInstance: "orders-cache", naming.LabelEngine: "redis", naming.LabelComponent: component,
			naming.LabelTeam: "1e3", naming.LabelCostCenter: "4411",
		}, labels)
	}
}

// Argo CD tracks objects by label or annotation. Passing either on would make it
// claim, and prune, what the Controller creates.
func TestAdopt_DoesNotCopyTrackingMetadata(t *testing.T) {
	instance := redistest.NewInstance(func(i *v1alpha1.RedisInstance) {
		i.Labels["app.kubernetes.io/instance"] = "fleet"
		i.Annotations = map[string]string{"argocd.argoproj.io/tracking-id": "fleet"}
	})
	object := fromYAML(t, "{kind: Service, metadata: {name: x, labels: {app: redis-ha}}}")
	adopt(object, instance)
	assert.Equal(t, map[string]string{
		"app": "redis-ha", naming.LabelManagedBy: "nanaki", naming.LabelInstance: "orders-cache", naming.LabelEngine: "redis",
	}, object.GetLabels())
	assert.Empty(t, object.GetAnnotations())
	assert.Equal(t, "redis", object.GetNamespace())
	owner := object.GetOwnerReferences()[0]
	assert.Equal(t, "RedisInstance", owner.Kind)
	assert.Equal(t, instance.UID, owner.UID)
	assert.True(t, *owner.Controller)
	assert.True(t, *owner.BlockOwnerDeletion)
}

func TestFind_WantsExactlyOne(t *testing.T) {
	service := fromYAML(t, "kind: Service")
	_, err := find([]*unstructured.Unstructured{service}, "Deployment")
	assert.ErrorContains(t, err, "no Deployment")
	_, err = find([]*unstructured.Unstructured{service, service}, "Service")
	assert.ErrorContains(t, err, "more than one Service")
}

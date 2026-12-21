package foreignapi

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

// The examples are those of SPEC 9.3. Going from YAML through the Go types to an
// API server with the upstream CRDs proves two things: the types cover every
// field Nanaki writes, and the real operators define those fields.
func TestToUnstructured_ProducesWhatTheUpstreamCRDsAccept(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	kube := kubetest.Start(t, scheme, "test/fixtures/crds")
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dragonfly"}}
	require.NoError(t, kube.Create(t.Context(), namespace))

	t.Run("Dragonfly", func(t *testing.T) {
		stored := createExample(t, kube, "testdata/dragonfly.yaml", &Dragonfly{})
		read, err := FromUnstructured[Dragonfly](stored)
		require.NoError(t, err)
		assert.Equal(t, DragonflyGVK, stored.GroupVersionKind())
		assert.EqualValues(t, 2, read.Spec.Replicas)
		assert.Equal(t, "session-store-tls", read.Spec.TLSSecretRef.Name)
	})
	t.Run("Certificate", func(t *testing.T) {
		stored := createExample(t, kube, "testdata/certificate.yaml", &Certificate{})
		read, err := FromUnstructured[Certificate](stored)
		require.NoError(t, err)
		assert.Equal(t, CertificateGVK, stored.GroupVersionKind())
		assert.Equal(t, "internal-ca", read.Spec.IssuerRef.Name)
	})
}

func TestFromUnstructured_ReportsWhichObjectIsMalformed(t *testing.T) {
	object := &unstructured.Unstructured{Object: map[string]any{
		"kind": "Dragonfly", "metadata": map[string]any{"namespace": "dragonfly", "name": "broken"},
		"spec": map[string]any{"replicas": "two"},
	}}

	_, err := FromUnstructured[Dragonfly](object)

	require.ErrorContains(t, err, "Dragonfly dragonfly/broken")
}

// createExample decodes a manifest strictly into typed, converts it and creates
// it, returning what the API server stored.
func createExample(t *testing.T, kube client.Client, path string, typed any) *unstructured.Unstructured {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, yaml.UnmarshalStrict(content, typed))
	object, err := ToUnstructured(typed)
	require.NoError(t, err)
	require.NoError(t, kube.Create(t.Context(), object))
	return object
}

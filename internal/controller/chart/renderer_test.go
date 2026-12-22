package chart

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/types"
)

func TestRenderer_Render(t *testing.T) {
	chart, err := Load()
	require.NoError(t, err)
	renderer := NewRenderer(chart)
	built, err := BuildValues(everything())
	require.NoError(t, err)
	name := types.NamespacedName{Namespace: "redis", Name: "orders-cache"}
	capabilities := Capabilities{KubeVersion: "v1.37.0", ServiceMonitors: true}

	first, err := renderer.Render(t.Context(), name, built, capabilities)
	require.NoError(t, err)

	t.Run("without hooks or notes", func(t *testing.T) {
		for _, object := range first {
			assert.Contains(t, expectedKinds, object.GetKind(), object.GetName())
		}
	})
	// Reconciles run in parallel and share the chart.
	t.Run("same result every time, also in parallel", func(t *testing.T) {
		var group sync.WaitGroup
		for range 8 {
			group.Go(func() {
				again, err := renderer.Render(t.Context(), name, built, capabilities)
				assert.NoError(t, err)
				assert.Equal(t, first, again)
			})
		}
		group.Wait()
	})
	t.Run("without the ServiceMonitor API", func(t *testing.T) {
		objects, err := renderer.Render(t.Context(), name, built, Capabilities{KubeVersion: "v1.37.0"})
		require.NoError(t, err)
		assert.Len(t, objects, len(first)-2)
	})
	t.Run("unknown Kubernetes version", func(t *testing.T) {
		_, err := renderer.Render(t.Context(), name, built, Capabilities{})
		assert.ErrorContains(t, err, "version")
	})
}

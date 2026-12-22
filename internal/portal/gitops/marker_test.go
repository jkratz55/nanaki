package gitops

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

func TestMarker(t *testing.T) {
	document, err := marker("prod-east", instancespec.EngineDragonfly, "dragonfly")
	require.NoError(t, err)
	assert.Equal(t, `apiVersion: v1
data:
  cluster: prod-east
  engine: dragonfly
kind: ConfigMap
metadata:
  labels:
    app.kubernetes.io/managed-by: nanaki
  name: nanaki-fleet-marker
  namespace: dragonfly
`, string(document))
}

func TestMarkerPath(t *testing.T) {
	assert.Equal(t, "clusters/kind/redis/_nanaki.yaml", markerPath(redisFile))
}

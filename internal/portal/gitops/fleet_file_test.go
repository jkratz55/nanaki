package gitops

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClusterOf(t *testing.T) {
	for _, tt := range []struct {
		base, path, cluster string
	}{
		{"clusters", "clusters/kind/redis/a.yaml", "kind"},
		{"a/b/", "a/b/kind/dragonfly/a.yaml", "kind"},
		{".", "kind/redis/a.yaml", "kind"},
		{"clusters", "clusters/kind/redis/_nanaki.yaml", ""},
		{"clusters", "clusters/kind/redis/README.md", ""},
		{"clusters", "clusters/kind/postgres/a.yaml", ""},
		{"clusters", "clusters/kind/redis/old/a.yaml", ""},
		{"clusters", "clusters/a.yaml", ""},
		{"clusters", "other/kind/redis/a.yaml", ""},
	} {
		cluster, isInstance := clusterOf(tt.base, tt.path)
		assert.Equal(t, tt.cluster != "", isInstance, tt.path)
		if isInstance {
			assert.Equal(t, tt.cluster, cluster, tt.path)
		}
	}
}

func TestIsID(t *testing.T) {
	assert.True(t, isID("01891f0e-0000-7000-8000-000000000001"))
	for _, text := range []string{"", "x", "{01891f0e-0000-7000-8000-000000000001}", "01891F0E-0000-7000-8000-000000000001"} {
		assert.False(t, isID(text), text)
	}
}

func TestPrintable(t *testing.T) {
	assert.Equal(t, "ä\ufffdb\ufffd", printable("ä\x00b\xff"))
}

package inventory

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
)

func TestObjects_PodsWhere(t *testing.T) {
	found := newObjects()
	one, two := newPod("one", "", map[string]string{"a": "1", "b": "1"}), newPod("two", "", map[string]string{"a": "1"})
	found.pods["redis"] = []*corev1.Pod{one, two}
	assert.Equal(t, []*corev1.Pod{one, two}, found.podsWhere("redis", hasLabels(map[string]string{"a": "1"})))
	assert.Equal(t, []*corev1.Pod{one}, found.podsWhere("redis", hasLabels(map[string]string{"a": "1", "b": "1"})))
	assert.Empty(t, found.podsWhere("other", hasLabels(nil)))
}

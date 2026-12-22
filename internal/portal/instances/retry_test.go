package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

func TestChangeBetween(t *testing.T) {
	before := instancespec.InstanceSpec{Dragonfly: &instancespec.DragonflyOptions{Shards: 2, Snapshot: &instancespec.SnapshotOptions{Cron: "a"}}}
	after := instancespec.InstanceSpec{TLS: true, Dragonfly: &instancespec.DragonflyOptions{Shards: 4, Snapshot: &instancespec.SnapshotOptions{}}}
	assert.Equal(t, Change{TLS: new(true), Dragonfly: &DragonflyChange{Shards: new(4), SnapshotCron: new("")}}, changeBetween(before, after, nil))
	assert.Equal(t, Change{Dragonfly: &DragonflyChange{}}, changeBetween(after, after, nil))
}

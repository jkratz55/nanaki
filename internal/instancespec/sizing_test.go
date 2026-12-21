package instancespec

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRedisMaxMemoryMb(t *testing.T) {
	assert.Equal(t, 3072, RedisMaxMemoryMb(4096, 75))
	assert.Equal(t, 191, RedisMaxMemoryMb(255, 75), "rounds down, so that the limit is never exceeded")
}

func TestRedisStorageGb(t *testing.T) {
	tests := []struct {
		name     string
		memoryMb int
		factor   float64
		want     int
	}{
		{name: "whole number", memoryMb: 4096, factor: 2, want: 8},
		{name: "rounds up", memoryMb: 1280, factor: 2, want: 3},
		{name: "just over a whole number", memoryMb: 1025, factor: 1, want: 2},
		{name: "never below one", memoryMb: 256, factor: 1, want: 1},
		{name: "ignores floating-point error", memoryMb: 10240, factor: 1.1, want: 11},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, RedisStorageGb(tt.memoryMb, tt.factor))
		})
	}
}

func TestSentinelQuorum(t *testing.T) {
	assert.Equal(t, 2, SentinelQuorum(3))
	assert.Equal(t, 3, SentinelQuorum(5))
	assert.Equal(t, 4, SentinelQuorum(7))
}

func TestDragonflySnapshotStorageGb(t *testing.T) {
	assert.Equal(t, 16, DragonflySnapshotStorageGb(8192, 2))
}

func TestDragonflyTieringStorageGb(t *testing.T) {
	assert.Equal(t, 32, DragonflyTieringStorageGb(8192))
}

func TestDragonflyVCPUs(t *testing.T) {
	assert.Equal(t, 8, DragonflyVCPUs(4, 2))
}

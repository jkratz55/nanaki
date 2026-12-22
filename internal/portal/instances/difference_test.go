package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
)

func TestCompare(t *testing.T) {
	before, after := instancespectest.DragonflySpec(), instancespectest.DragonflySpec()
	assert.Empty(t, Compare(&before, &after))
	after.MemoryMb = 16384
	after.Config = map[string]string{"slowlog_max_len": "100"}
	after.Dragonfly.Snapshot.Cron = ""
	after.Dragonfly.Tiering = &instancespec.TieringOptions{StorageGb: 100, StorageClassName: "fast"}
	assert.Equal(t, []Difference{
		{Field: "memoryMb", From: 8192, To: 16384},
		{Field: "dragonfly.snapshot.cron", From: "0 */6 * * *", To: ""},
		{Field: "dragonfly.tiering.storageGb", To: 100},
		{Field: "dragonfly.tiering.storageClassName", To: "fast"},
		{Field: "config.slowlog_max_len", To: "100"},
		{Field: "config.cache_mode", From: "true"},
	}, Compare(&before, &after))
}

func TestCompare_WithNothing(t *testing.T) {
	spec := instancespectest.RedisSpec()
	all := Compare(nil, &spec)
	assert.Len(t, all, 12)
	assert.Equal(t, Difference{Field: "engine", To: "redis"}, all[0])
	assert.Len(t, Compare(&spec, nil), 12)
	assert.Empty(t, Compare(nil, nil))
}

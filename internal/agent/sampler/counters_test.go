package sampler

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

// fixture reads the output of a real server.
func fixture(t *testing.T, name string) redisconn.Info {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "..", "test", "fixtures", "info", name+".txt"))
	require.NoError(t, err)
	return redisconn.ParseInfo(string(text))
}

func TestNewCounters(t *testing.T) {
	tests := map[string]counters{
		"redis-8.12-master":    {netInput: 677, netOutput: 167 - 130, cpuSeconds: 0.011584 + 0.025495},
		"dragonfly-2.2-master": {rejected: -1, netInput: 503, netOutput: 283, cpuSeconds: 0.30440 + 0.38742},
	}
	for name, want := range tests {
		assert.Equal(t, want, newCounters(fixture(t, name)), name)
	}
	assert.EqualValues(t, 403-389, newCounters(fixture(t, "redis-8.12-replica")).netInput, "without the replication")
	info := redisconn.ParseInfo("# Stats\nkeyspace_hits:1\nkeyspace_misses:2\nevicted_keys:3\nexpired_keys:4\nrejected_connections:5\n")
	assert.Equal(t, counters{hits: 1, misses: 2, evicted: 3, expired: 4, rejected: 5}, newCounters(info))
}

func TestCounters_Since(t *testing.T) {
	before := counters{hits: 1, misses: 1, evicted: 1, expired: 1, rejected: 1, netInput: 1, netOutput: 1, cpuSeconds: 1}
	after := counters{hits: 2, misses: 3, evicted: 4, expired: 5, rejected: 6, netInput: 7, netOutput: 8, cpuSeconds: 9}
	assert.Equal(t, counters{hits: 1, misses: 2, evicted: 3, expired: 4, rejected: 5, netInput: 6, netOutput: 7, cpuSeconds: 8},
		after.since(before))
	assert.Equal(t, counters{}, before.since(after), "nothing shrinks")
}

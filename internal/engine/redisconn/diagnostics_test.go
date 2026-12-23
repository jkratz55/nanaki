package redisconn

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

func TestParseClientList(t *testing.T) {
	clients := parseClientList("id=3 addr=10.0.0.1:5000 name= idle=12 flags=N cmd=client|list\nnonsense\n\nid=4 idle=x\n")
	require.Len(t, clients, 2)
	assert.Equal(t, "10.0.0.1:5000", clients[0]["addr"])
	assert.Equal(t, "client|list", clients[0]["cmd"])
	assert.Equal(t, 12*time.Second, clients[0].Idle())
	assert.Zero(t, clients[1].Idle())
}

func TestReadLatencyHistory(t *testing.T) {
	client := open(t, Options{Address: enginetest.StartRedis(t, "--latency-monitor-threshold", "5", "--enable-debug-command", "yes")})
	samples, err := ReadLatencyHistory(t.Context(), client, "command")
	require.NoError(t, err)
	assert.Empty(t, samples)
	require.NoError(t, client.Do(t.Context(), "DEBUG", "SLEEP", "0.02").Err())
	samples, err = ReadLatencyHistory(t.Context(), client, "command")
	require.NoError(t, err)
	require.Len(t, samples, 1)
	assert.GreaterOrEqual(t, samples[0].Latency, 20*time.Millisecond)
	assert.WithinDuration(t, time.Now(), samples[0].Time, 10*time.Second)

	stats, err := ReadMemoryStats(t.Context(), client)
	require.NoError(t, err)
	assert.IsType(t, int64(0), stats["total.allocated"])
	assert.IsType(t, float64(0), stats["peak.percentage"], "RESP 2 has only text for this")
}

func TestParseStats(t *testing.T) {
	stats, ok := parseStats([]any{"keys.count", int64(2), "dataset.percentage", "74.5", "db.0", []any{"overhead", int64(1)}, "a", "x", "b", "nan", "c", "-inf"})
	require.True(t, ok)
	assert.Equal(t, map[string]any{
		"keys.count": int64(2), "dataset.percentage": 74.5, "db.0": map[string]any{"overhead": int64(1)},
		"a": "x", "b": "nan", "c": "-inf", // JSON has no numbers for these.
	}, stats)
	for _, nonsense := range [][]any{{"a"}, {int64(1), int64(2)}, {"a", []any{"b"}}} {
		_, ok = parseStats(nonsense)
		assert.False(t, ok, nonsense)
	}
}

package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

// largeResult returns the result of a command with a body of about 1000 bytes.
func largeResult(t *testing.T, id string) *agentpb.CommandResult {
	t.Helper()
	body, err := structpb.NewStruct(map[string]any{"text": strings.Repeat("x", 1000)})
	require.NoError(t, err)
	return &agentpb.CommandResult{CommandId: id, Status: agentpb.CommandResult_STATUS_SUCCEEDED, Result: body}
}

func idsOf(results []*agentpb.CommandResult) []string {
	var ids []string
	for _, result := range results {
		ids = append(ids, result.GetCommandId())
	}
	return ids
}

func TestResultCache_ForgetsWhatWasUsedLeastRecently(t *testing.T) {
	cache := newResultCache(2, 1<<20)
	cache.add(largeResult(t, "a"), time.Now())
	cache.add(largeResult(t, "b"), time.Now())
	require.NotNil(t, cache.get("a"))
	cache.add(largeResult(t, "c"), time.Now())
	assert.Nil(t, cache.get("b"))
	assert.NotNil(t, cache.get("a").GetResult())
	assert.NotNil(t, cache.get("c").GetResult())
	assert.Len(t, cache.byID, 2)
	assert.Less(t, cache.bytes, 2100)
}

// How a command ended must be known even if its result was large. Otherwise it would run
// again when it arrives again.
func TestResultCache_DropsOnlyTheBodyOfLargeResults(t *testing.T) {
	cache := newResultCache(100, 2500)
	first := largeResult(t, "a")
	for _, result := range []*agentpb.CommandResult{first, largeResult(t, "b"), largeResult(t, "c")} {
		cache.add(result, time.Now())
	}
	assert.LessOrEqual(t, cache.bytes, 2500)
	dropped := cache.get("a")
	assert.Equal(t, agentpb.CommandResult_STATUS_SUCCEEDED, dropped.GetStatus())
	assert.Equal(t, "result no longer cached", dropped.GetErrorMessage())
	assert.Nil(t, dropped.GetResult())
	assert.NotNil(t, first.GetResult(), "it may be waiting to be sent")
	assert.NotNil(t, cache.get("b").GetResult())

	cache = newResultCache(100, 10)
	cache.add(largeResult(t, "alone"), time.Now())
	assert.Nil(t, cache.get("alone").GetResult())
	assert.Zero(t, cache.bytes)
}

func TestResultCache_Since(t *testing.T) {
	cache := newResultCache(100, 1<<20)
	start := time.Now()
	for i, id := range []string{"a", "b", "c"} {
		cache.add(largeResult(t, id), start.Add(time.Duration(i)*time.Second))
	}
	assert.Equal(t, []string{"b", "c"}, idsOf(cache.since(start.Add(time.Second))))
	assert.Equal(t, []string{"a", "b", "c"}, idsOf(cache.since(time.Time{})))
	assert.Empty(t, cache.since(start.Add(time.Minute)))
}

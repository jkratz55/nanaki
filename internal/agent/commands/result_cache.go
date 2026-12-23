package commands

import (
	"container/list"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

const messageNotCached = "result no longer cached"

// resultCache remembers the results of the latest commands. Large ones may lose their body,
// but how a command ended is known as long as the command itself. It is not safe for
// concurrent use.
type resultCache struct {
	maxResults, maxBytes int
	bytes                int                      // of all bodies
	byID                 map[string]*list.Element // of cachedResult
	order                *list.List               // the most recently used first
}

// cachedResult is a result, which is never changed because it may be waiting to be sent.
type cachedResult struct {
	result     *agentpb.CommandResult
	finishedAt time.Time
	bytes      int // of the body
}

func newResultCache(maxResults, maxBytes int) *resultCache {
	return &resultCache{maxResults: maxResults, maxBytes: maxBytes, byID: map[string]*list.Element{}, order: list.New()}
}

// add remembers the result of a command that is not in the cache.
func (c *resultCache) add(result *agentpb.CommandResult, finishedAt time.Time) {
	added := &cachedResult{result: result, finishedAt: finishedAt, bytes: proto.Size(result.GetResult()) + len(result.GetSealed())}
	c.byID[result.GetCommandId()] = c.order.PushFront(added)
	c.bytes += added.bytes
	if c.order.Len() > c.maxResults {
		oldest := entryOf(c.order.Remove(c.order.Back()))
		c.bytes -= oldest.bytes
		delete(c.byID, oldest.result.GetCommandId())
	}
	for element := c.order.Back(); element != nil && c.bytes > c.maxBytes; element = element.Prev() {
		c.dropBody(entryOf(element.Value))
	}
}

func (c *resultCache) dropBody(entry *cachedResult) {
	if entry.bytes == 0 {
		return
	}
	c.bytes -= entry.bytes
	entry.bytes = 0
	entry.result = &agentpb.CommandResult{
		CommandId: entry.result.GetCommandId(), Status: entry.result.GetStatus(), ErrorCode: entry.result.GetErrorCode(),
		ErrorMessage: messageNotCached, StartedAt: entry.result.GetStartedAt(), FinishedAt: entry.result.GetFinishedAt(),
	}
}

// get returns the result of a command, or nil.
func (c *resultCache) get(id string) *agentpb.CommandResult {
	element := c.byID[id]
	if element == nil {
		return nil
	}
	c.order.MoveToFront(element)
	return entryOf(element.Value).result
}

// since returns the results of the commands that finished at t or later.
func (c *resultCache) since(t time.Time) []*agentpb.CommandResult {
	var results []*agentpb.CommandResult
	for element := c.order.Back(); element != nil; element = element.Prev() {
		if entry := entryOf(element.Value); !entry.finishedAt.Before(t) {
			results = append(results, entry.result)
		}
	}
	return results
}

func entryOf(value any) *cachedResult {
	return value.(*cachedResult) //nolint:forcetypeassert // The list contains nothing else.
}

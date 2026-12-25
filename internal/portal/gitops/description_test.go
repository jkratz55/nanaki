package gitops

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

func TestDescription(t *testing.T) {
	before, after := instancespectest.RedisSpec(), instancespectest.RedisSpec()
	after.MemoryMb, after.Config = 8192, map[string]string{"maxmemory-policy": "a|b\n[x](y)"}
	d := description{
		change:   dbgen.ChangeRequest{ID: "c-1", Type: "update", SpecBefore: &before, SpecAfter: &after, Reason: "more\n# orders"},
		instance: dbgen.Instance{ID: "i-1", Name: "orders-cache", Engine: "redis"}, requester: "dev@example.com", portalURL: "https://nanaki",
	}
	assert.Equal(t, "nanaki: update redis orders-cache in dev", d.title())
	assert.Equal(t, "nanaki: update redis orders-cache in dev\n\nChange-Id: c-1\nInstance-Id: i-1\nRequested-By: dev@example.com\n", d.commitMessage())
	assert.Equal(t, `[Change request in Nanaki](https://nanaki/changes/c-1), requested by dev\@example.com

Reason: more \# orders

| Field | From | To |
| --- | --- | --- |
| memoryMb | 4096 | 8192 |
| config.maxmemory-policy | allkeys-lru | a\|b \[x\](y) |

What this means:

- Pods will be replaced one at a time.
`, d.pullRequest())
	d.change.OverwriteManualEdits = true
	assert.Contains(t, d.pullRequest(), "- What was edited in the fleet repository by hand will be overwritten.\n")

	d.change.SpecAfter = d.change.SpecBefore
	assert.Contains(t, d.pullRequest(), "written anew, with the current settings")

	d.change.Type, d.change.SpecAfter, d.change.Reason, d.requester = "delete", nil, "", ""
	assert.Equal(t, "nanaki: delete redis orders-cache in dev", d.title())
	assert.NotContains(t, d.commitMessage(), "Requested-By")
	assert.Contains(t, d.pullRequest(), "all of its data")
}

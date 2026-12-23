package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestActivityHandler_ListInstanceActivity(t *testing.T) {
	r := start(t)
	cluster, _, team := recordSome(t, r)
	r.execute(t, `UPDATE clusters SET connected = true`)
	instance := r.instance(t, "a").ID.String()
	startAgent(t, r, cluster).answer = func(command *agentpb.Command) *agentpb.CommandResult {
		if command.GetReveal() == nil {
			return nil // The test decides how that ends.
		}
		return &agentpb.CommandResult{Status: agentpb.CommandResult_STATUS_FAILED, ErrorCode: agentpb.CommandResult_ERROR_CODE_BUSY}
	}
	// All of it is also in the audit log, some of it more than once.
	r.refused(t, ada, http.MethodPut, "/instances/"+instance+"/assignment", object{"teamId": nil}, http.StatusForbidden)
	r.call(t, administrator, http.MethodPut, "/instances/"+instance+"/assignment", object{"teamId": team, "costCenterId": nil}, nil)
	r.refused(t, ada, http.MethodPost, "/instances/"+instance+"/credentials/reveal", nil, http.StatusBadGateway)
	restart := operate(t, r, ada, "a", object{"kind": "restart"}).ID.String()
	operate(t, r, administrator, "b", object{"kind": "restart"})
	const change = "01891f0e-0000-7000-8000-000000000001"
	r.execute(t, `INSERT INTO change_requests (id, instance_id, type, source, status, merge_policy, created_at)
		VALUES ('`+change+`', '`+instance+`', 'update', 'git', 'applied', 'auto', now() - interval '1 day')`)
	r.execute(t, `UPDATE operations SET status = 'succeeded' WHERE kind = 'restart'`)

	list := func(query string) (summaries []string, found apigen.ActivityList) {
		require.Equal(t, http.StatusOK, r.call(t, ada, http.MethodGet, "/instances/"+instance+"/activity"+query, nil, &found).status)
		return convert(found.Items, func(a apigen.Activity) string {
			return string(a.Type) + ": " + a.Summary + " by " + a.Actor.Email + " " + a.Actor.Name
		}), found
	}
	all := []string{
		"operation: Restart succeeded by ada@example.com ada@example.com",
		"audit: Password requested, but not revealed by ada@example.com ada@example.com",
		"audit: Team assigned by root@example.com root@example.com",
		"change_request: Change applied by  Git",
	}
	summaries, found := list("")
	assert.Equal(t, all, summaries)
	assert.Equal(t, len(all), found.Total)
	assert.Equal(t, restart, found.Items[0].Ref.ID.String())
	assert.Equal(t, change, found.Items[3].Ref.ID.String())
	summaries, found = list("?pageSize=2&page=2")
	assert.Equal(t, all[2:], summaries)
	assert.Equal(t, len(all), found.Total)
	r.refused(t, "bob@example.com", http.MethodGet, "/instances/"+instance+"/activity", nil, http.StatusNotFound)
}

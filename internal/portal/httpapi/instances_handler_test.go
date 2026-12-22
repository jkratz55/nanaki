package httpapi

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

const (
	redisRelease = agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE
	dragonfly    = agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY
)

// recordSome creates two teams, of which ada@example.com belongs to the first, and the
// instances a (team one), b (team two), c and cache-d (no team).
func recordSome(t *testing.T, r running) (cluster, environment, team string) {
	t.Helper()
	cluster = r.create(t, "/admin/clusters", object{"name": "prod", "displayName": "Production"})
	environment = r.create(t, "/admin/environments", object{"name": "live", "displayName": "Live", "clusterId": cluster, "settings": object{}})
	team = r.create(t, "/teams", object{"slug": "one", "name": "One"})
	r.create(t, "/teams", object{"slug": "two", "name": "Two"})
	r.call(t, administrator, http.MethodPost, "/teams/"+team+"/members", object{"email": "ada@example.com", "role": "member"}, nil)
	for _, instance := range []struct {
		name, team, version string
		kind                agentpb.ResourceKind
		phase               agentpb.Phase
		memoryMb            int64
	}{
		{"a", "one", "8.12.1", redisRelease, agentpb.Phase_PHASE_READY, 1024},
		{"b", "two", "8.9.0", redisRelease, agentpb.Phase_PHASE_DEGRADED, 4096},
		{"c", "", "1.38.0-rc1", dragonfly, agentpb.Phase_PHASE_READY, 2048},
		{"cache-d", "", "latest", redisRelease, agentpb.Phase_PHASE_FAILED, 512},
	} {
		r.record(t, cluster, &agentpb.Instance{
			Ref: &agentpb.InstanceRef{Kind: instance.kind, Name: instance.name}, Phase: instance.phase, Version: instance.version,
			MemoryBytes: instance.memoryMb << 20, Labels: map[string]string{naming.LabelTeam: instance.team},
		})
	}
	return cluster, environment, team
}

func TestInstancesHandler_ListInstances(t *testing.T) {
	r := start(t)
	cluster, environment, team := recordSome(t, r)
	nothing := uuid.NewString()
	list := func(email, query string) (names []string, total int) {
		t.Helper()
		var found apigen.InstanceList
		require.Equal(t, http.StatusOK, r.call(t, email, http.MethodGet, "/instances?"+query, nil, &found).status, query)
		return convert(found.Items, func(item apigen.InstanceSummary) string { return item.Name }), found.Total
	}
	for query, want := range map[string][]string{
		"":                                 {"a", "b", "c", "cache-d"},
		"sort=name":                        {"a", "b", "c", "cache-d"},
		"sort=-name":                       {"cache-d", "c", "b", "a"},
		"sort=createdAt":                   {"a", "b", "c", "cache-d"},
		"sort=-createdAt":                  {"cache-d", "c", "b", "a"},
		"sort=status":                      {"b", "cache-d", "a", "c"},
		"sort=-status":                     {"a", "c", "cache-d", "b"},
		"sort=memoryMb":                    {"cache-d", "a", "c", "b"},
		"sort=-memoryMb":                   {"b", "c", "a", "cache-d"},
		"sort=version":                     {"c", "b", "a", "cache-d"},
		"sort=-version":                    {"a", "b", "c", "cache-d"},
		"engine=dragonfly":                 {"c"},
		"environment=live&name=a":          {"a"},
		"environment=other":                {},
		"environmentId=" + environment:     {"a", "b", "c", "cache-d"},
		"environmentId=" + nothing:         {},
		"clusterId=" + cluster:             {"a", "b", "c", "cache-d"},
		"clusterId=" + nothing:             {},
		"teamId=" + team:                   {"a"},
		"status=degraded&status=failed":    {"b", "cache-d"},
		"managed=true":                     {},
		"managed=false&engine=redis":       {"a", "b", "cache-d"},
		"name=cache":                       {},
		"q=CA":                             {"cache-d"},
		"q=%25":                            {},
		"page=2&pageSize=3":                {"cache-d"},
		"includeDeleted=true&status=ready": {"a", "c"},
	} {
		names, total := list(administrator, query)
		assert.Equal(t, want, names, query)
		if query != "page=2&pageSize=3" {
			assert.Equal(t, len(want), total, query)
		}
	}
	names, total := list("ada@example.com", "")
	assert.Equal(t, []string{"a"}, names)
	assert.Equal(t, 1, total)
	names, total = list("eve@example.com", "")
	assert.Empty(t, names)
	assert.Zero(t, total)

	r.execute(t, `UPDATE instances SET status = 'deleted', deleted_at = now() WHERE name = 'a';
		UPDATE instances SET status = 'rejected' WHERE name = 'b'`)
	names, total = list(administrator, "")
	assert.Equal(t, []string{"c", "cache-d"}, names)
	assert.Equal(t, 2, total)
	names, total = list(administrator, "includeDeleted=true")
	assert.Len(t, names, 4)
	assert.Equal(t, 4, total)
	names, _ = list("ada@example.com", "includeDeleted=true")
	assert.Equal(t, []string{"a"}, names)
}

func TestInstancesHandler_WithoutCaller(t *testing.T) {
	_, err := (&instancesHandler{}).ListInstances(t.Context(), apigen.ListInstancesRequestObject{})
	assert.ErrorIs(t, err, auth.ErrUnauthenticated)
}

func TestInstancesHandler_GetInstance_OnlyForTheTeam(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	mine, theirs, nobodys := "/instances/"+r.instance(t, "a").ID.String(), "/instances/"+r.instance(t, "b").ID.String(),
		"/instances/"+r.instance(t, "c").ID.String()
	var detail apigen.InstanceDetail
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, mine, nil, &detail).status)
	assert.Equal(t, "One", detail.Team.Name)
	assert.True(t, detail.Permissions.Operate)
	assert.False(t, detail.Permissions.AssignTeam)
	assert.True(t, r.instance(t, "a").Permissions.AssignTeam)
	messages := map[string]bool{}
	for _, path := range []string{theirs, nobodys, "/instances/" + uuid.NewString()} {
		messages[r.refused(t, "ada@example.com", http.MethodGet, path, nil, http.StatusNotFound).Message] = true
	}
	assert.Len(t, messages, 1, "nothing tells whether there is such an instance")
	r.refused(t, administrator, http.MethodGet, "/instances/"+uuid.NewString(), nil, http.StatusNotFound)
}

func TestInstancesHandler_GetInstance_ShowsWhatIsInProgress(t *testing.T) {
	r := start(t)
	cluster, _, _ := recordSome(t, r)
	assert.Nil(t, r.instance(t, "a").ActiveOperation)
	assert.Nil(t, r.instance(t, "a").OpenChangeRequest)
	id := r.instance(t, "a").ID.String()
	change := func(status, url, mergedAt string) string {
		change := uuid.NewString()
		r.execute(t, fmt.Sprintf(`INSERT INTO change_requests (id, instance_id, type, status, merge_policy, pr_url, merged_at)
			VALUES ('%s', '%s', 'update', '%s', 'auto', '%s', %s)`, change, id, status, url, mergedAt))
		return change
	}
	operation := func(kind, status string) string {
		operation := uuid.NewString()
		r.execute(t, fmt.Sprintf(`INSERT INTO operations (id, instance_id, cluster_id, kind, status, deadline)
			VALUES ('%s', '%s', '%s', '%s', '%s', now())`, operation, id, cluster, kind, status))
		return operation
	}
	change("applied", "https://git/1", "now()")
	change("failed", "https://git/2", "NULL")
	assert.Nil(t, r.instance(t, "a").OpenChangeRequest)
	merged := change("merged", "https://git/3", "now()")
	change("merged", "https://git/4", "now() - interval '1 hour'")
	detail := r.instance(t, "a")
	assert.Equal(t, merged, detail.OpenChangeRequest.ID.String())
	assert.Equal(t, "https://git/3", *detail.Links.PullRequest)
	open := change("awaiting_approval", "https://git/5", "NULL")
	detail = r.instance(t, "a")
	assert.Equal(t, open, detail.OpenChangeRequest.ID.String())
	assert.Equal(t, apigen.ChangeRequestStatus("awaiting_approval"), detail.OpenChangeRequest.Status)
	assert.Equal(t, "https://git/5", *detail.Links.PullRequest)

	operation("restart", "succeeded")
	operation("diagnostic", "running")
	assert.Nil(t, r.instance(t, "a").ActiveOperation)
	restart := operation("restart", "running")
	active := r.instance(t, "a").ActiveOperation
	require.NotNil(t, active)
	assert.Equal(t, restart, active.ID.String())
	assert.Equal(t, apigen.OperationKindRestart, active.Kind)
	assert.Nil(t, r.instance(t, "b").ActiveOperation)
	assert.Nil(t, r.instance(t, "b").OpenChangeRequest)
}

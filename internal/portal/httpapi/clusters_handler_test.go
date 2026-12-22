package httpapi

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestClustersHandler_ListClusters(t *testing.T) {
	r := start(t)
	for _, name := range []string{"b", "c", "a"} {
		r.create(t, "/admin/clusters", object{"name": name, "displayName": name})
	}
	r.execute(t, `UPDATE clusters SET connected = true WHERE name = 'b'`)
	list := func(query string) (names []string, info apigen.PageInfo) {
		var list apigen.ClusterList
		require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/admin/clusters"+query, nil, &list).status)
		for _, item := range list.Items {
			names = append(names, item.Name)
		}
		return names, apigen.PageInfo{Page: list.Page, PageSize: list.PageSize, Total: list.Total}
	}
	names, info := list("")
	assert.Equal(t, []string{"a", "b", "c"}, names)
	assert.Equal(t, apigen.PageInfo{Page: 1, PageSize: 25, Total: 3}, info)
	names, info = list("?sort=-name&pageSize=2")
	assert.Equal(t, []string{"c", "b"}, names)
	assert.Equal(t, apigen.PageInfo{Page: 1, PageSize: 2, Total: 3}, info)
	names, _ = list("?page=2&pageSize=2")
	assert.Equal(t, []string{"c"}, names)
	names, info = list("?connected=false")
	assert.Equal(t, []string{"a", "c"}, names)
	assert.Equal(t, 2, info.Total)
}

func TestClustersHandler_GetCluster(t *testing.T) {
	r := start(t)
	id := r.create(t, "/admin/clusters", object{"name": "prod", "displayName": "Production", "description": "Frankfurt"})
	r.create(t, "/admin/clusters", object{"name": "other", "displayName": "Other"})
	get := func() (cluster apigen.Cluster) {
		require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/admin/clusters/"+id, nil, &cluster).status)
		return cluster
	}
	cluster := get()
	assert.Equal(t, "Frankfurt", cluster.Description)
	assert.Nil(t, cluster.Capabilities, "no Agent has connected yet")
	assert.Nil(t, cluster.Environment)
	assert.Empty(t, cluster.Warnings)

	r.create(t, "/admin/environments", object{
		"name": "production", "displayName": "Live", "clusterId": id, "settings": object{"production": true},
	})
	r.execute(t, `UPDATE clusters SET connected_at = now(), agent_version = '1.2.3',
		capabilities = '{"redisInstanceCrd": true, "watchNamespaces": null}' WHERE name = 'prod'`)
	cluster = get()
	require.NotNil(t, cluster.Environment)
	assert.Equal(t, "Live", cluster.Environment.DisplayName)
	assert.True(t, cluster.Environment.Production)
	require.NotNil(t, cluster.Capabilities)
	assert.True(t, cluster.Capabilities.RedisInstanceCrd)
	assert.Equal(t, "1.2.3", *cluster.AgentVersion)
	assert.Empty(t, cluster.Warnings, "all namespaces are watched")

	r.execute(t, `UPDATE clusters SET capabilities = '{"watchNamespaces": ["redis"]}' WHERE name = 'prod'`)
	cluster = get()
	require.Len(t, cluster.Warnings, 1)
	assert.Equal(t, "namespace_not_watched", cluster.Warnings[0].Code)
	assert.Contains(t, cluster.Warnings[0].Message, `"dragonfly"`)
	r.refused(t, administrator, http.MethodGet, "/admin/clusters/"+uuid.NewString(), nil, http.StatusNotFound)
}

func TestNamespaceWarnings_IgnoresEnginesThatAreOff(t *testing.T) {
	settings := instancespec.DefaultEnvironmentSettings()
	assert.Len(t, namespaceWarnings(settings, []string{"elsewhere"}), 2)
	settings.Dragonfly.Enabled = false
	assert.Len(t, namespaceWarnings(settings, []string{"elsewhere"}), 1)
}

func TestClustersHandler_UpdateAndDelete(t *testing.T) {
	r := start(t)
	path := "/admin/clusters/" + r.create(t, "/admin/clusters", object{"name": "prod", "displayName": "Production"})
	var cluster apigen.Cluster
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPatch, path, object{"displayName": "Live"}, &cluster).status)
	assert.Equal(t, "Live", cluster.DisplayName)
	r.refused(t, administrator, http.MethodPatch, path, object{"name": "other"}, http.StatusUnprocessableEntity)
	require.Equal(t, http.StatusNoContent, r.call(t, administrator, http.MethodDelete, path, nil, nil).status)
	r.refused(t, administrator, http.MethodDelete, path, nil, http.StatusNotFound)
}

func TestClustersHandler_Tokens(t *testing.T) {
	r := start(t)
	path := "/admin/clusters/" + r.create(t, "/admin/clusters", object{"name": "prod", "displayName": "Production"}) + "/tokens"
	var created apigen.CreatedClusterToken
	response := r.call(t, administrator, http.MethodPost, path, object{"description": "first"}, &created)
	require.Equal(t, http.StatusCreated, response.status)
	assert.Equal(t, "no-store", response.header.Get("Cache-Control"))
	assert.NotEmpty(t, created.Token)
	for _, entry := range r.logs.All() {
		assert.NotContains(t, entry.ContextMap(), created.Token)
	}

	var list apigen.ClusterTokenList
	r.call(t, administrator, http.MethodGet, path, nil, &list)
	require.Len(t, list.Items, 1)
	assert.Equal(t, created.ID, list.Items[0].ID)
	assert.Equal(t, "first", list.Items[0].Description)
	require.NotNil(t, list.Items[0].CreatedBy)
	assert.Equal(t, administrator, list.Items[0].CreatedBy.Email)
	assert.Nil(t, list.Items[0].RevokedAt)

	require.Equal(t, http.StatusNoContent, r.call(t, administrator, http.MethodDelete, path+"/"+created.ID.String(), nil, nil).status)
	r.call(t, administrator, http.MethodGet, path, nil, &list)
	assert.NotNil(t, list.Items[0].RevokedAt)
	r.refused(t, administrator, http.MethodGet, "/admin/clusters/"+uuid.NewString()+"/tokens", nil, http.StatusNotFound)
}

package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestCatalogHandler_ListCatalogEnvironments(t *testing.T) {
	r := start(t)
	for i, name := range []string{"first", "second"} {
		cluster := r.create(t, "/admin/clusters", object{"name": name, "displayName": name})
		r.create(t, "/admin/environments", object{
			"name": name, "displayName": "The " + name, "clusterId": cluster, "active": i == 0,
			"settings": object{
				"production": true, "tls": object{"issuerKind": "ClusterIssuer", "issuerName": "ca"},
				"redis": object{"maxMemoryMb": 2048}, "dragonfly": object{"enabled": false, "maxShards": 3},
			},
		})
	}
	var list apigen.CatalogEnvironmentList
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/catalog/environments", nil, &list).status)
	require.Len(t, list.Items, 1, "only active ones")
	assert.Equal(t, 1, list.Total)
	assert.Equal(t, 1, list.PageSize)
	item := list.Items[0]
	assert.Equal(t, "first", item.Name)
	assert.Equal(t, "The first", item.DisplayName)
	assert.Equal(t, "first", item.Cluster.Name)
	assert.True(t, item.Production)
	assert.True(t, item.TLSAvailable)
	assert.False(t, item.KeyVaultEnabled)
	assert.True(t, item.Redis.Enabled)
	assert.Equal(t, 2048, item.Redis.MaxMemoryMb)
	assert.Equal(t, "redis", item.Redis.Namespace)
	assert.False(t, item.Dragonfly.Enabled)
	assert.Equal(t, 3, item.Dragonfly.MaxShards)
	assert.Equal(t, "dragonfly", item.Dragonfly.Namespace)
}

func TestCatalogHandler_ListCatalogVersions(t *testing.T) {
	r := start(t)
	r.create(t, "/admin/versions", object{"engine": "redis", "version": "8.98.0", "image": "a:1", "status": "disabled"})
	r.create(t, "/admin/versions", object{"engine": "redis", "version": "8.99.0", "image": "a:2", "status": "deprecated"})
	versions := func(query string) (found []string) {
		var list apigen.CatalogVersionList
		require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/catalog/versions"+query, nil, &list).status)
		for _, item := range list.Items {
			found = append(found, string(item.Engine)+" "+item.Version)
		}
		assert.Len(t, found, list.Total)
		return found
	}
	redis, all := versions("?engine=redis"), versions("")
	assert.Contains(t, redis, "redis 8.99.0", "a deprecated version may be kept")
	assert.NotContains(t, all, "redis 8.98.0")
	for _, version := range redis {
		assert.Contains(t, version, "redis ")
	}
	assert.Greater(t, len(all), len(redis))
}

func TestCatalogHandler_ListCatalogCostCenters(t *testing.T) {
	r := start(t)
	r.create(t, "/admin/cost-centers", object{"code": "CC-1", "name": "Platform"})
	r.create(t, "/admin/cost-centers", object{"code": "CC-2", "name": "Old", "active": false})
	var list apigen.CatalogCostCenterList
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/catalog/cost-centers", nil, &list).status)
	require.Len(t, list.Items, 1)
	assert.Equal(t, "CC-1", list.Items[0].Code)
	assert.Equal(t, "Platform", list.Items[0].Name)
}

func TestCatalogHandler_ListCatalogConfigKeys(t *testing.T) {
	r := start(t)
	r.create(t, "/admin/config-keys", object{"engine": "redis", "key": "made-up", "valueType": "int", "min": 1, "max": 5})
	r.create(t, "/admin/config-keys", object{"engine": "redis", "key": "not-now", "valueType": "int", "status": "disabled"})
	var list apigen.CatalogConfigKeyList
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/catalog/config-keys?engine=redis", nil, &list).status)
	found := map[string]apigen.CatalogConfigKey{}
	for _, item := range list.Items {
		assert.Equal(t, apigen.EngineRedis, item.Engine)
		found[item.Key] = item
	}
	assert.NotContains(t, found, "not-now")
	require.Contains(t, found, "made-up")
	assert.EqualValues(t, 1, *found["made-up"].Min)
	assert.EqualValues(t, 5, *found["made-up"].Max)
	assert.Nil(t, found["made-up"].Pattern)
}

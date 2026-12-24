package httpapi

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestEnvironmentsHandler(t *testing.T) {
	r := start(t)
	cluster := r.create(t, "/admin/clusters", object{"name": "prod", "displayName": "Production"})
	id := r.create(t, "/admin/environments", object{
		"name": "production", "displayName": "Production", "clusterId": cluster, "sortOrder": 3,
		"settings": object{"networkPolicy": object{"monitoringNamespaces": nil}, "redis": object{"maxMemoryMb": 2048}},
	})
	path := "/admin/environments/" + id
	var environment apigen.Environment
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, path, nil, &environment).status)
	assert.Equal(t, cluster, environment.Cluster.ID.String())
	assert.Equal(t, "prod", environment.Cluster.Name)
	assert.Equal(t, 3, environment.SortOrder)
	assert.True(t, environment.Active)
	assert.Equal(t, 2048, environment.Settings.Redis.MaxMemoryMb)
	assert.Equal(t, "redis", environment.Settings.Redis.Namespace, "a default")

	body := object{"displayName": "Live", "active": false, "settings": object{"redis": object{"maxMemoryMb": 4096}}}
	put := func(etag string, body object, target any) int {
		return r.callWith(t, administrator, http.MethodPut, path, http.Header{"If-Match": {etag}}, body, target).status
	}
	outdated := environment.Etag
	require.Equal(t, http.StatusOK, put(environment.Etag, body, &environment))
	assert.Equal(t, "Live", environment.DisplayName)
	assert.False(t, environment.Active)
	assert.Equal(t, 3, environment.SortOrder, "absent means unchanged")
	assert.Equal(t, 4096, environment.Settings.Redis.MaxMemoryMb)

	var refusal apigen.ErrorResponse
	require.Equal(t, http.StatusUnprocessableEntity,
		put(environment.Etag, object{"settings": object{"redis": object{"maxMemoryMb": -1}}}, &refusal))
	require.NotNil(t, refusal.Error.Fields)
	assert.Contains(t, (*refusal.Error.Fields)[0].Field, "settings.redis.")
	assert.Equal(t, http.StatusUnprocessableEntity, put(environment.Etag, object{"clusterId": uuid.NewString()}, nil))

	// Somebody saves a form that was open while the environment changed.
	assert.Equal(t, http.StatusPreconditionFailed, put(outdated, object{"settings": object{}}, nil))
	r.refused(t, administrator, http.MethodPut, path, object{"sortOrder": 4}, http.StatusPreconditionRequired)
	var unchanged apigen.Environment
	r.call(t, administrator, http.MethodGet, path, nil, &unchanged)
	assert.Equal(t, environment, unchanged)
	assert.Equal(t, http.StatusOK, put(environment.Etag, object{"sortOrder": 3}, &unchanged))
	assert.Equal(t, environment.Etag, unchanged.Etag, "nothing has changed")
	r.refused(t, administrator, http.MethodGet, "/admin/environments/"+uuid.NewString(), nil, http.StatusNotFound)
	r.refused(t, administrator, http.MethodPut, "/admin/environments/"+uuid.NewString(), object{}, http.StatusNotFound)

	var list apigen.EnvironmentList
	r.call(t, administrator, http.MethodGet, "/admin/environments?page=2", nil, &list)
	assert.Empty(t, list.Items)
	assert.Equal(t, 1, list.Total)
}

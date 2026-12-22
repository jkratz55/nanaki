package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestConfigKeysHandler(t *testing.T) {
	r := start(t)
	id := r.create(t, "/admin/config-keys", object{
		"engine": "redis", "key": "made-up", "valueType": "int", "min": 1, "max": 5, "pattern": nil, "description": "Nothing",
	})
	path := "/admin/config-keys/" + id
	var key apigen.ConfigKey
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPatch, path, object{"min": 2, "max": nil}, &key).status)
	assert.EqualValues(t, 2, *key.Min)
	assert.Nil(t, key.Max, "null removes the limit")
	assert.Equal(t, "Nothing", key.Description)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPatch, path, object{"status": "disabled"}, &key).status)
	assert.Equal(t, apigen.ConfigKeyStatus("disabled"), key.Status)
	assert.NotNil(t, key.Min)
	r.refused(t, administrator, http.MethodPatch, path, object{"valueType": "bool"}, http.StatusUnprocessableEntity)

	enum := object{"engine": "dragonfly", "key": "mode", "valueType": "enum", "enumValues": []string{"a", "b"}}
	r.create(t, "/admin/config-keys", enum)
	var list apigen.ConfigKeyList
	r.call(t, administrator, http.MethodGet, "/admin/config-keys?engine=dragonfly&pageSize=100", nil, &list)
	found := false
	for _, item := range list.Items {
		assert.Equal(t, apigen.EngineDragonfly, item.Engine)
		if item.Key == "mode" {
			found = true
			assert.Equal(t, []string{"a", "b"}, item.EnumValues)
		}
	}
	assert.True(t, found)
	r.call(t, administrator, http.MethodGet, "/admin/config-keys?engine=redis&pageSize=100", nil, &list)
	assert.Contains(t, list.Items, key, "also disabled ones")
}

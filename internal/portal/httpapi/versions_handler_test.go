package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestVersionsHandler(t *testing.T) {
	r := start(t)
	id := r.create(t, "/admin/versions", object{
		"engine": "dragonfly", "version": "9.10.0", "image": "a:1", "status": "disabled", "notes": "Note", "licenseNote": "License",
		"countsTowardVcpuLimit": true,
	})
	r.create(t, "/admin/versions", object{"engine": "dragonfly", "version": "9.9.0", "image": "a:2"})
	var list apigen.VersionList
	require.Equal(t, http.StatusOK,
		r.call(t, administrator, http.MethodGet, "/admin/versions?engine=dragonfly&pageSize=2", nil, &list).status)
	require.Len(t, list.Items, 2)
	assert.Greater(t, list.Total, 2)
	assert.Equal(t, "9.10.0", list.Items[0].Version, "the newest first, and also disabled ones")
	assert.Equal(t, "9.9.0", list.Items[1].Version)
	assert.Equal(t, "a:1", list.Items[0].Image)
	assert.Equal(t, "Note", list.Items[0].Notes)
	assert.Equal(t, "License", list.Items[0].LicenseNote)
	assert.True(t, list.Items[0].CountsTowardVcpuLimit)
	r.call(t, administrator, http.MethodGet, "/admin/versions?engine=redis&pageSize=100", nil, &list)
	for _, item := range list.Items {
		assert.Equal(t, apigen.EngineRedis, item.Engine)
	}

	var version apigen.Version
	body := object{"status": "active", "isDefault": true, "image": "a:3", "countsTowardVcpuLimit": false, "licenseNote": ""}
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPatch, "/admin/versions/"+id, body, &version).status)
	assert.Equal(t, apigen.VersionStatus("active"), version.Status)
	assert.True(t, version.IsDefault)
	assert.Equal(t, "a:3", version.Image)
	assert.Equal(t, "Note", version.Notes)
	assert.Empty(t, version.LicenseNote)
	assert.False(t, version.CountsTowardVcpuLimit)
	r.refused(t, administrator, http.MethodPatch, "/admin/versions/"+id, object{"version": "1.0.0"}, http.StatusUnprocessableEntity)
}

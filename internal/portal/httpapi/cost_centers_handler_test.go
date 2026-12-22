package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestCostCentersHandler(t *testing.T) {
	r := start(t)
	id := r.create(t, "/admin/cost-centers", object{"code": "CC-2", "name": "Platform"})
	r.create(t, "/admin/cost-centers", object{"code": "CC-1", "name": "Old", "active": false})
	var list apigen.CostCenterList
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/admin/cost-centers?pageSize=1", nil, &list).status)
	require.Len(t, list.Items, 1)
	assert.Equal(t, 2, list.Total)
	assert.Equal(t, "CC-1", list.Items[0].Code)
	assert.False(t, list.Items[0].Active, "administrators see all")

	var costCenter apigen.CostCenter
	body := object{"name": "Shared", "active": false}
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPatch, "/admin/cost-centers/"+id, body, &costCenter).status)
	assert.Equal(t, "CC-2", costCenter.Code)
	assert.Equal(t, "Shared", costCenter.Name)
	assert.False(t, costCenter.Active)
	r.refused(t, administrator, http.MethodPatch, "/admin/cost-centers/"+id, object{"code": "CC-3"}, http.StatusUnprocessableEntity)
}

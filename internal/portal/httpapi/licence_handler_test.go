package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestLicenceHandler_GetDragonflyLicense(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	read := func(r running) (usage apigen.DragonflyLicense) {
		require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/admin/dragonfly-license", nil, &usage).status)
		return usage
	}
	assert.Equal(t, apigen.DragonflyLicense{Limit: 100, Enforced: true, Instances: []apigen.LicensedInstance{}}, read(r))
	r.execute(t, `UPDATE instances SET version = '2.9.9', vcpus = 12 WHERE name = 'c'`)
	assert.Equal(t, apigen.DragonflyLicense{Limit: 100, Enforced: true, Used: 12, Instances: []apigen.LicensedInstance{
		{ID: r.instance(t, "c").ID, Name: "c", Cluster: "prod", Version: "2.9.9", Vcpus: 12},
	}}, read(r))
	r.refused(t, ada, http.MethodGet, "/admin/dragonfly-license", nil, http.StatusForbidden)
}

func TestLicenceHandler_GetDragonflyLicense_Limits(t *testing.T) {
	for _, test := range []struct {
		limits config.DragonflyConfig
		want   bool
	}{
		{config.DragonflyConfig{LicenseVCPULimit: 200}, false},
		{config.DragonflyConfig{EnforceLicenseLimit: true}, false}, // There is nothing to enforce.
	} {
		r := startWith(t, func(settings *config.Config) { settings.Dragonfly = test.limits })
		var usage apigen.DragonflyLicense
		r.call(t, administrator, http.MethodGet, "/admin/dragonfly-license", nil, &usage)
		assert.Equal(t, test.limits.LicenseVCPULimit, usage.Limit)
		assert.Equal(t, test.want, usage.Enforced)
	}
}

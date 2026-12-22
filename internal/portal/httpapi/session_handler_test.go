package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestSessionHandler_GetCapabilities(t *testing.T) {
	r := start(t)
	var capabilities apigen.Capabilities
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/capabilities", nil, &capabilities).status)
	assert.Contains(t, capabilities.Engines["redis"].Diagnostics, apigen.DiagnosticKindLatency)
	assert.NotContains(t, capabilities.Engines["dragonfly"].Diagnostics, apigen.DiagnosticKindLatency)
	assert.Contains(t, capabilities.ResourceKinds["redis_instance"].Operations, apigen.OperationKindRotateCredentials)
	assert.NotContains(t, capabilities.ResourceKinds["redis_ha_release"].Operations, apigen.OperationKindRotateCredentials)
	assert.Contains(t, capabilities.ResourceKinds, "dragonfly")
}

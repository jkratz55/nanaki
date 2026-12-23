package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewInstanceDiagnoseCommand(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST "+instancePath+"/operations", 202, clitest.Operation("diagnostic", "queued", nil))
	portal.Answer("GET "+operationPath, 200, clitest.Diagnostic("logs", map[string]any{
		"pod": "orders-server-0", "container": "redis", "lines": []string{"first", "\x1b[2Jsecond"}, "truncated": false,
	}))
	terminal := clitest.NewSignedInTerminal(t, portal)
	result := terminal.Run("instance", "diagnose", "orders", "logs", "--pod", "orders-server-0", "--tail", "2", "--previous", "--container", "redis")
	assert.Zero(t, result.Code, result.Err)
	assert.Equal(t, "first\n\\x1b[2Jsecond\n", result.Out, "a log must not control the terminal")
	assert.JSONEq(t, `{"kind": "diagnostic", "params": {
		"diagnostic": "logs", "pod": "orders-server-0", "tailLines": 2, "previous": true, "container": "redis"
	}}`, portal.Only("POST "+instancePath+"/operations").Body)
	assert.Contains(t, terminal.Run("instance", "diagnose", "orders", "logs", "-o", "json").Out, `"kind": "logs"`)

	portal.Refuse("POST "+instancePath+"/operations", 422, "diagnostic_not_supported", "Dragonfly has no memory doctor.")
	assert.Equal(t, 5, terminal.Run("instance", "diagnose", "orders", "memory-doctor").Code)
}

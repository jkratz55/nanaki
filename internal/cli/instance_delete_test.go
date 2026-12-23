package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewInstanceDeleteCommand(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST "+instancePath+"/delete", 202,
		apiclient.InstanceDeletion{ChangeRequest: clitest.Change(clitest.Redis(), "delete", "pending")})
	terminal := clitest.NewSignedInTerminal(t, portal)

	for _, input := range []string{"", "yes\n", "order\n"} {
		result := terminal.RunWithInput(input, "instance", "delete", "prod/orders")
		assert.Equal(t, 1, result.Code)
		assert.Contains(t, result.Err, "This deletes prod/orders and all of its data. It cannot be undone.\nType orders to confirm: ")
		assert.Contains(t, result.Err, "nothing was changed")
	}
	assert.Empty(t, portal.Requests("POST "+instancePath+"/delete"))

	result := terminal.RunWithInput("orders\n", "instance", "delete", "prod/orders", "--reason", "Unused")
	assert.Zero(t, result.Code, result.Err)
	assert.Equal(t, clitest.ChangeID.String()+"\n", result.Out)
	assert.JSONEq(t, `{"confirmName": "orders", "reason": "Unused"}`, portal.Only("POST "+instancePath+"/delete").Body)
}

func TestNewInstanceDeleteCommand_Waits(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST "+instancePath+"/delete", 202,
		apiclient.InstanceDeletion{ChangeRequest: clitest.Change(clitest.Redis(), "delete", "pending")})
	portal.Answer("GET /change-requests/"+clitest.ChangeID.String(), 200, clitest.Change(clitest.Redis(), "delete", "applied"))
	result := clitest.NewSignedInTerminal(t, portal).Run("instance", "delete", "orders", "--yes", "--wait")
	assert.Zero(t, result.Code, result.Err)
	assert.Contains(t, result.Err, "The instance is deleted.")
	assert.Empty(t, result.Out)
}

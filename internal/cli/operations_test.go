package cli_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

var timePattern = regexp.MustCompile(`(?m)^\d\d:\d\d:\d\d  `)

func TestNewInstanceRestartCommand_AsksAsTheEnvironmentDemands(t *testing.T) {
	test := clitest.Redis()
	test.Environment.Production, test.Replicas = false, 1
	portal := portalWith(t, test)
	portal.Answer("POST "+instancePath+"/operations", 202, clitest.Operation("restart", "queued", nil))
	terminal := clitest.NewSignedInTerminal(t, portal)
	result := terminal.RunWithInput("y\n", "instance", "restart", "orders")
	assert.Zero(t, result.Code, result.Err)
	assert.Contains(t, result.Err, "There is only one, so it cannot be used until the new one is ready. Go on? [y/N]")
	assert.Equal(t, clitest.OperationID.String()+"\n", result.Out)
	assert.JSONEq(t, `{"kind": "restart", "confirmName": "orders"}`, portal.Only("POST "+instancePath+"/operations").Body)

	portal.Answer("GET "+instancePath, 200, clitest.Redis())
	assert.Equal(t, 1, terminal.RunWithInput("y\n", "instance", "restart", "orders").Code, "production needs the name")
	assert.Zero(t, terminal.RunWithInput("orders\n", "instance", "restart", "orders").Code)
}

func TestNewInstanceRestartCommand_SaysThatDataIsLost(t *testing.T) {
	test := clitest.Dragonfly()
	test.Environment.Production, test.Replicas = false, 1
	portal := portalWith(t, test)
	portal.Answer("POST "+instancePath+"/operations", 202, clitest.Operation("restart", "queued", nil))
	terminal := clitest.NewSignedInTerminal(t, portal)
	assert.NotContains(t, terminal.RunWithInput("y\n", "instance", "restart", "orders").Err, "DATA")

	test.Dragonfly.SnapshotStorageGb = nil
	portal.Answer("GET "+instancePath, 200, test)
	result := terminal.RunWithInput("y\n", "instance", "restart", "orders")
	assert.Contains(t, result.Err, "ALL ITS DATA WILL BE LOST")
	assert.Equal(t, 1, result.Code, "a yes is not enough")
	assert.Zero(t, terminal.RunWithInput(test.Name+"\n", "instance", "restart", "orders").Code)
}

func TestNewInstanceFlushCommand(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST "+instancePath+"/operations", 202, clitest.Operation("flush", "queued", nil))
	flushed := func(database any) any {
		return map[string]any{"masterPod": "orders-server-0", "db": database, "keysBefore": 1}
	}
	terminal := clitest.NewSignedInTerminal(t, portal)

	portal.Answer("GET "+operationPath, 200, clitest.Operation("flush", "succeeded", flushed(nil)))
	result := terminal.RunWithInput("orders\n", "instance", "flush", "orders")
	assert.Zero(t, result.Code, result.Err)
	assert.Contains(t, result.Err, "This deletes all data of prod/orders. It cannot be undone.")
	assert.Equal(t, "All databases are empty. There was 1 key before.\n", result.Out)

	portal.Answer("GET "+operationPath, 200, clitest.Operation("flush", "succeeded", flushed(0)))
	result = terminal.RunWithInput("orders\n", "instance", "flush", "orders", "--db", "0")
	assert.Contains(t, result.Err, "all data in database 0 of prod/orders")
	assert.Contains(t, result.Out, "Database 0 is empty.")
	requests := portal.Requests("POST " + instancePath + "/operations")
	assert.JSONEq(t, `{"kind": "flush", "confirmName": "orders"}`, requests[0].Body)
	assert.JSONEq(t, `{"kind": "flush", "confirmName": "orders", "params": {"db": 0}}`, requests[1].Body)
}

func TestNewInstanceRotateCommand(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST "+instancePath+"/operations", 202, clitest.Operation("rotate_credentials", "queued", nil))
	portal.Answer("GET "+operationPath, 200, clitest.Operation("rotate_credentials", "succeeded", map[string]any{
		"passwordVersion": 4, "finalizeAfter": "2026-07-30T13:00:00Z", "keyVaultSynced": true,
	}))
	result := clitest.NewSignedInTerminal(t, portal).RunWithInput("orders", "instance", "rotate-password", "orders", "--wait")
	assert.Zero(t, result.Code, result.Err)
	assert.Contains(t, result.Err, "The old one works for a while")
	assert.Equal(t, "Version 4 of the password is in use. The previous one works until 2026-07-30 13:00:00 UTC. "+
		"Azure Key Vault has the new one.\n", result.Out)
}

func TestNewOperationCommand(t *testing.T) {
	portal := clitest.NewPortal(t)
	failed := clitest.Operation("flush", "failed", nil)
	message := "no master"
	failed.ErrorMessage = &message
	portal.Answer("GET "+operationPath, 200, failed)
	terminal := clitest.NewSignedInTerminal(t, portal)
	result := terminal.Run("operation", "get", clitest.OperationID.String())
	assert.Zero(t, result.Code, "it was found")
	assert.Contains(t, result.Out, "Error:      no master")

	result = terminal.Run("operation", "get", clitest.OperationID.String(), "--wait")
	assert.Equal(t, 7, result.Code)
	assert.Contains(t, result.Out, "Error:      no master")
}

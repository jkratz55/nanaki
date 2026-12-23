package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

// change is a change of an instance that was just accepted.
func change(instance apiclient.InstanceDetail, kind apiclient.ChangeRequestType) apiclient.InstanceChange {
	request := clitest.Change(instance, kind, apiclient.ChangeRequestStatusPending)
	return apiclient.InstanceChange{Instance: instance, ChangeRequest: &request, Warnings: []apiclient.Warning{}}
}

func create(engine string, more ...string) []string {
	return append([]string{
		"instance", "create", engine, "--name", "orders", "--env", "prod", "--team", "payments", "--cost-center", "CC-4411",
		"--version", "8.12.2", "--memory", "4Gi", "--replicas", "3",
	}, more...)
}

func TestNewInstanceCreateCommand_Redis(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	accepted := change(clitest.Redis(), "create")
	accepted.Warnings = []apiclient.Warning{{Code: "single_replica", Message: "There is no failover."}}
	portal.Answer("POST /instances", 202, accepted)
	result := clitest.NewSignedInTerminal(t, portal).Run(create("redis", "--tls", "--config", "save=900 1, 300 10", "--config", "timeout=60",
		"--reason", "Sale")...)
	assert.Zero(t, result.Code, result.Err)
	assert.Equal(t, clitest.ChangeID.String()+"\n", result.Out, "nothing but the ID")
	assert.Contains(t, result.Err, "Warning: There is no failover.")
	assert.JSONEq(t, `{
		"engine": "redis", "name": "orders", "version": "8.12.2", "memoryMb": 4096, "replicas": 3, "tls": true, "reason": "Sale",
		"config": {"save": "900 1, 300 10", "timeout": "60"}, "dragonfly": null,
		"environmentId": "`+clitest.EnvironmentID.String()+`", "teamId": "`+clitest.TeamID.String()+`",
		"costCenterId": "`+clitest.CostCenterID.String()+`"
	}`, portal.Only("POST /instances").Body)
}

func TestNewInstanceCreateCommand_Dragonfly(t *testing.T) {
	tests := []struct {
		flags    []string
		expected string
	}{
		{nil, `{"shards": 4, "snapshot": null, "tieringStorageGb": null}`},
		{[]string{"--snapshots"}, `{"shards": 4, "snapshot": {"cron": "", "storageGb": null}, "tieringStorageGb": null}`},
		{[]string{"--snapshot-cron", "0 3 * * *", "--snapshot-storage", "16Gi", "--tiering-storage", "64Gi"},
			`{"shards": 4, "snapshot": {"cron": "0 3 * * *", "storageGb": 16}, "tieringStorageGb": 64}`},
	}
	for _, test := range tests {
		portal := portalWith(t, clitest.Dragonfly())
		portal.Answer("POST /instances", 202, change(clitest.Dragonfly(), "create"))
		result := clitest.NewSignedInTerminal(t, portal).Run(create("dragonfly", append(test.flags, "--shards", "4")...)...)
		assert.Zero(t, result.Code, result.Err)
		assert.Contains(t, portal.Only("POST /instances").Body, compact(t, test.expected))
	}
}

func TestNewInstanceCreateCommand_RefusesWhatCannotBeSent(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	terminal := clitest.NewSignedInTerminal(t, portal)
	for _, arguments := range [][]string{
		create("redis", "--memory", "4"),
		create("redis", "--memory", "4GB"),
		create("redis", "--config", "timeout"),
		create("redis", "--config", "a=1", "--config", "a=2"),
		create("redis", "--shards", "4"),
		create("redis", "--env", "test"),
		create("redis", "--team", "nobody"),
		create("redis", "--cost-center", "CC-1"),
		create("dragonfly"),
		create("dragonfly", "--shards", "4", "--snapshot-storage", "16Gi"),
	} {
		assert.Equal(t, 2, terminal.Run(arguments...).Code, arguments)
	}
	assert.Empty(t, portal.Requests("POST /instances"))
}

func TestNewInstanceCreateCommand_ShowsWhatThePortalRefuses(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Refuse("POST /instances", 422, "validation_failed", "The request is invalid.",
		apiclient.FieldError{Field: "memoryMb", Code: "out_of_range", Message: "Must be at most 2048."},
		apiclient.FieldError{Field: "name", Code: "invalid", Message: "Must begin with a letter."})
	result := clitest.NewSignedInTerminal(t, portal).Run(create("redis")...)
	assert.Equal(t, 5, result.Code)
	assert.Empty(t, result.Out)
	assert.Equal(t, "Error: The request is invalid.\n  memoryMb: Must be at most 2048.\n  name: Must begin with a letter.\n"+
		"Request ID: request-1\n", result.Err)
}

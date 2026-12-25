package cli_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

var instancePath = "/instances/" + clitest.InstanceID.String()

func compact(t *testing.T, document string) string {
	t.Helper()
	var compacted bytes.Buffer
	require.NoError(t, json.Compact(&compacted, []byte(document)))
	return compacted.String()
}

// changeable returns a Portal that accepts changes of an instance, with these consequences.
func changeable(t *testing.T, instance apiclient.InstanceDetail, consequences ...apiclient.ConsequenceCode) *clitest.Portal {
	t.Helper()
	portal := portalWith(t, instance)
	derived := &apiclient.DerivedSpec{MergePolicy: "approval", Changes: []apiclient.Consequence{}}
	for _, code := range consequences {
		derived.Changes = append(derived.Changes, apiclient.Consequence{Code: code, Message: "Consequence " + string(code)})
	}
	portal.Answer("POST "+instancePath+"/validate", 200, apiclient.ValidationResult{
		Valid: true, Fields: []apiclient.FieldError{}, Warnings: []apiclient.Warning{}, Derived: derived,
	})
	portal.Answer("PUT "+instancePath, 202, change(instance, "update"))
	return portal
}

func update(more ...string) []string {
	return append([]string{"instance", "update", "orders"}, more...)
}

func TestNewInstanceUpdateCommand_ShowsTheChangeAndAsks(t *testing.T) {
	portal := changeable(t, clitest.Redis(), "rolling_restart")
	terminal := clitest.NewSignedInTerminal(t, portal)
	arguments := update("--memory", "8Gi", "--version", "8.12.2", "--config", "timeout=0", "--config", "hz=", "--unset-config",
		"maxmemory-policy", "--team", "search", "--reason", "Sale")
	for input, code := range map[string]int{"": 1, "\n": 1, "no\n": 1, "y": 0} {
		result := terminal.RunWithInput(input, arguments...)
		assert.Equal(t, code, result.Code, input)
		assert.Contains(t, result.Err, "Changes of prod/orders:\n"+
			"  memory: 4Gi -> 8Gi\n  hz: - -> -\n  maxmemory-policy: noeviction -> -\n  timeout: 60 -> 0\n  team: payments -> search\n"+
			"What this means:\n  Consequence rolling_restart\nPlatform Engineering has to approve the change.\nChange orders? [y/N]")
	}
	request := portal.Only("PUT " + instancePath)
	assert.Equal(t, `"9f2c"`, request.Header.Get("If-Match"))
	assert.JSONEq(t, `{"memoryMb": 8192, "config": {"timeout": "0", "hz": ""}, "teamId": "`+clitest.OtherTeamID.String()+`", "reason": "Sale"}`,
		request.Body)
	assert.JSONEq(t, request.Body, portal.Requests("POST " + instancePath + "/validate")[0].Body, "what was checked is what is sent")
}

func TestNewInstanceUpdateCommand_ChangesDragonfly(t *testing.T) {
	portal := changeable(t, clitest.Dragonfly())
	result := clitest.NewSignedInTerminal(t, portal).Run(update("--shards", "8", "--snapshot-cron", "", "--yes")...)
	assert.Zero(t, result.Code, result.Err)
	assert.Contains(t, result.Err, "  shards: 4 -> 8\n  snapshot schedule: 0 3 * * * -> -\n")
	assert.JSONEq(t, `{"dragonfly": {"shards": 8, "snapshotCron": ""}}`, portal.Only("PUT "+instancePath).Body)
}

func TestNewInstanceUpdateCommand_WantsAcknowledgements(t *testing.T) {
	for code, flag := range map[apiclient.ConsequenceCode]string{
		"tls_protocol_change": "--acknowledge-tls-change", "manual_edits_overwritten": "--overwrite-manual-edits",
		"data_loss": "--acknowledge-data-loss",
	} {
		portal := changeable(t, clitest.Redis(), code)
		terminal := clitest.NewSignedInTerminal(t, portal)
		result := terminal.Run(update("--tls=false", "--yes")...)
		assert.Equal(t, 5, result.Code, "--yes is not enough")
		assert.Contains(t, result.Err, flag+": add this flag")
		assert.Empty(t, portal.Requests("PUT "+instancePath))

		assert.Zero(t, terminal.Run(update("--tls=false", "--yes", flag)...).Code)
		assert.Len(t, portal.Requests("PUT "+instancePath), 1)
	}
}

func TestNewInstanceUpdateCommand_PassesOnTheAcknowledgements(t *testing.T) {
	portal := changeable(t, clitest.Redis())
	result := clitest.NewSignedInTerminal(t, portal).Run(update("--version", "8.2.1", "--allow-downgrade", "--yes")...)
	assert.Zero(t, result.Code)
	assert.JSONEq(t, `{"version": "8.2.1", "allowDowngrade": true}`, portal.Only("PUT "+instancePath).Body)
}

func TestNewInstanceUpdateCommand_OverwritesManualEditsWithoutAnotherChange(t *testing.T) {
	portal := changeable(t, clitest.Redis())
	assert.Zero(t, clitest.NewSignedInTerminal(t, portal).Run(update("--overwrite-manual-edits", "--yes")...).Code)
	assert.JSONEq(t, `{"overwriteManualEdits": true}`, portal.Only("PUT "+instancePath).Body)
}

func TestNewInstanceUpdateCommand_HasNothingToDo(t *testing.T) {
	portal := changeable(t, clitest.Redis())
	result := clitest.NewSignedInTerminal(t, portal).Run(update("--memory", "4096Mi", "--config", "timeout=60")...)
	assert.Zero(t, result.Code)
	assert.Contains(t, result.Err, "Nothing to change")
	assert.Empty(t, portal.Requests("PUT "+instancePath))
}

func TestNewInstanceUpdateCommand_SaysWhatIsNotPossible(t *testing.T) {
	portal := changeable(t, clitest.Redis())
	terminal := clitest.NewSignedInTerminal(t, portal)
	portal.Answer("POST "+instancePath+"/validate", 200, apiclient.ValidationResult{
		Fields: []apiclient.FieldError{{Field: "replicas", Code: "invalid", Message: "Must be odd."}}, Warnings: []apiclient.Warning{},
	})
	result := terminal.Run(update("--replicas", "4", "--yes")...)
	assert.Equal(t, 5, result.Code)
	assert.Contains(t, result.Err, "  replicas: Must be odd.\n")

	unmanaged := clitest.Redis()
	unmanaged.DesiredSpec, unmanaged.DesiredSpecEtag = nil, nil
	portal.Answer("GET "+instancePath, 200, unmanaged)
	portal.Refuse("POST "+instancePath+"/validate", 422, "not_managed", "Nanaki does not manage this instance.")
	result = terminal.Run(update("--replicas", "5", "--yes")...)
	assert.Equal(t, 5, result.Code)
	assert.Contains(t, result.Err, "Nanaki does not manage this instance.")

	assert.Equal(t, 2, terminal.Run(update("--unset-config", "hz")...).Code)
}

func TestNewInstanceUpdateCommand_NoticesOthers(t *testing.T) {
	portal := changeable(t, clitest.Redis())
	portal.Refuse("PUT "+instancePath, 412, "precondition_failed", "The instance has changed.")
	result := clitest.NewSignedInTerminal(t, portal).Run(update("--replicas", "5", "--yes")...)
	assert.Equal(t, 1, result.Code)
	assert.Contains(t, result.Err, "somebody else has changed the instance")
}

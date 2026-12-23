package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewChangeCommand_List(t *testing.T) {
	portal := clitest.NewPortal(t)
	inGit := clitest.Change(clitest.Redis(), "update", "applied")
	inGit.RequestedBy, inGit.Source = nil, "git"
	portal.Answer("GET /change-requests", 200, map[string]any{
		"items": []apiclient.ChangeRequest{clitest.Change(clitest.Redis(), "create", "awaiting_approval"), inGit}, "page": 1, "pageSize": 2, "total": 312,
	})
	result := clitest.NewSignedInTerminal(t, portal).Run("change", "list", "--mine", "--status", "applied", "--status", "awaiting_approval", "--limit", "2")
	assert.Zero(t, result.Code, result.Err)
	id := clitest.ChangeID.String()
	assert.Equal(t, ""+
		"ID                                    INSTANCE  TYPE    STATUS             REQUESTED BY     CREATED\n"+
		id+"  orders    create  awaiting_approval  dev@example.com  2026-07-30 12:00:00 UTC\n"+
		id+"  orders    update  applied            Git              2026-07-30 12:00:00 UTC\n", result.Out)
	assert.Contains(t, result.Err, "the latest 2 of 312")
	assert.Equal(t, "page=1&pageSize=2&requestedByMe=true&status=applied&status=awaiting_approval",
		portal.Only("GET /change-requests").Query.Encode())
}

func TestNewChangeCommand_GetAndCancel(t *testing.T) {
	portal := clitest.NewPortal(t)
	change := clitest.Change(clitest.Redis(), "update", "awaiting_approval")
	blocked := "A build has failed"
	change.MergeBlockedReason = &blocked
	change.Diff = append(change.Diff, apiclient.ChangedField{Field: "config.hz", To: "20"}, apiclient.ChangedField{Field: "tls", From: true, To: false})
	portal.Answer("GET "+changePath, 200, change)
	terminal := clitest.NewSignedInTerminal(t, portal)
	result := terminal.Run("change", "get", clitest.ChangeID.String())
	assert.Contains(t, result.Out, "Not merged because:  A build has failed\n")
	assert.Contains(t, result.Out, "\nChanges\nFIELD      FROM  TO\nmemoryMb   4096  8192\nconfig.hz  -     20\ntls        true  false\n")

	action := apiclient.ChangeRequestPendingAction("cancel")
	change.PendingAction = &action
	portal.Answer("POST "+changePath+"/cancel", 200, change)
	assert.Contains(t, terminal.Run("change", "cancel", clitest.ChangeID.String()).Out, "Going on:            cancel\n")
	portal.Refuse("POST "+changePath+"/cancel", 409, "invalid_state", "The change request is merged.")
	assert.Equal(t, 1, terminal.Run("change", "cancel", clitest.ChangeID.String()).Code)
}

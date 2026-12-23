package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewInstanceGetCommand(t *testing.T) {
	result := clitest.NewSignedInTerminal(t, portalWith(t, clitest.Redis())).Run("instance", "get", "orders")
	assert.Zero(t, result.Code, result.Err)
	for _, line := range []string{
		"Instance:     prod/orders\n", "Engine:       redis 8.12.2\n", "Memory:       4Gi per pod\n", "Pods:         3 of 3 ready\n",
		"\nSettings\nmaxmemory-policy:  noeviction\ntimeout:           60\n",
		"Primary:    orders-haproxy.redis.svc.cluster.local:6379\n", "Read-only:  orders-haproxy.redis.svc.cluster.local:6380\n",
		"orders-server-1  replica  no: ImagePullBackOff         0  -                        -\n",
	} {
		assert.Contains(t, result.Out, line)
	}
}

func TestNewInstanceGetCommand_ShowsWhatNeedsALook(t *testing.T) {
	instance := clitest.Dragonfly()
	instance.Status, instance.StatusMessage = apiclient.InstanceStatusDegraded, "no master elected"
	instance.Stale, instance.ManifestDrift = true, true
	instance.OpenChangeRequest = &apiclient.ChangeRequestRef{
		ID: clitest.ChangeID, Type: apiclient.ChangeRequestTypeUpdate, Status: apiclient.ChangeRequestStatusAwaitingApproval,
	}
	vault := &instance.Connection.KeyVault
	vault.Configured, vault.SecretName, vault.Message = true, "nanaki-sessions", "Forbidden"
	result := clitest.NewSignedInTerminal(t, portalWith(t, instance)).Run("instance", "get", "sessions")
	for _, text := range []string{
		"degraded: no master elected", "disconnected since -", "somebody has edited", "update " + clitest.ChangeID.String() + ", awaiting_approval",
		"0 3 * * *, 16Gi", "nanaki-sessions, not up to date: Forbidden",
	} {
		assert.Contains(t, result.Out, text)
	}
}

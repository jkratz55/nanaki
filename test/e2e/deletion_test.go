package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/test/e2e/stack"
)

// TestDeletion_FreesTheName covers the suite "Deletion and name reuse". There is no Key Vault in
// the cluster, so its secret is left to the tests of the Controller.
func TestDeletion_FreesTheName(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	request := stack.NewDragonfly("reuse", 1)
	request.Dragonfly.Snapshot = &apiclient.CreateSnapshotOptions{} // It keeps its data on a volume.
	first := s.Provision(t, request)
	first.AwaitReady(t)
	password := first.Password(t)
	answer, err := s.Redis(t.Context(), first.Access(t, password), "SET greeting hello")
	require.NoError(t, err)
	require.Equal(t, "OK", answer)

	again := request
	again.Name = first.Name
	refusals := 0
	var second *stack.Instance
	first.Delete(t, func(instance apiclient.InstanceDetail) {
		if instance.Status == apiclient.InstanceStatusDeleted {
			return
		}
		created, err := s.TryProvision(t.Context(), again)
		if err == nil {
			// It has gone since the Portal was asked. Then this is the one that may have the name.
			second = s.Track(t, created)
			require.Equal(t, apiclient.InstanceStatusDeleted, first.Get(t).Status, "two instances have the same name")
			return
		}
		require.Equal(t, apiclient.ErrorCodeNameTaken, portal.CodeOf(err), err)
		refusals++
	})
	assert.Positive(t, refusals)

	if second == nil {
		second = s.Provision(t, request)
	}
	assert.Equal(t, first.Name, second.Name)
	assert.NotEqual(t, first.ID, second.ID)
	second.AwaitReady(t)
	fresh := second.Password(t)
	assert.NotEqual(t, password, fresh)
	size, err := s.Redis(t.Context(), second.Access(t, fresh), "DBSIZE")
	require.NoError(t, err)
	assert.Equal(t, "0", size)
}

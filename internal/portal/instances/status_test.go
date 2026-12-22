package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

func TestStatus_IsLive(t *testing.T) {
	assert.True(t, StatusMissing.IsLive())
	assert.True(t, StatusDeleting.IsLive())
	assert.False(t, StatusDeleted.IsLive())
	assert.False(t, StatusRejected.IsLive())
}

func TestStatus_AllowsChanges(t *testing.T) {
	for status, want := range map[Status][2]bool{ // changes, operations
		StatusRequested: {false, false}, StatusProvisioning: {true, true}, StatusReady: {true, true}, StatusUpdating: {true, true},
		StatusDegraded: {true, true}, StatusFailed: {true, true}, StatusMissing: {true, false}, StatusDeleting: {false, false},
		StatusDeleted: {false, false}, StatusRejected: {false, false},
	} {
		assert.Equal(t, want, [2]bool{status.AllowsChanges(), status.AllowsOperations()}, status)
	}
}

func TestDeriveStatus(t *testing.T) {
	observed := func(phase agentpb.Phase) State {
		return State{EverObserved: true, Observed: &agentpb.Instance{Phase: phase}}
	}
	managed := func(state State) State {
		state.Managed = true
		return state
	}
	ready := observed(agentpb.Phase_PHASE_READY)
	for name, test := range map[string]struct {
		state State
		want  Status
	}{
		"deleted beats everything":     {State{Deleted: true, Managed: true, DeleteMerged: true, Observed: ready.Observed}, StatusDeleted},
		"create declined":              {State{Managed: true, CreateRequest: "declined"}, StatusRejected},
		"create cancelled":             {State{Managed: true, CreateRequest: "cancelled"}, StatusRejected},
		"create failed":                {State{Managed: true, CreateRequest: "failed"}, StatusRejected},
		"create pending":               {State{Managed: true, CreateRequest: "pending"}, StatusRequested},
		"create has a pull request":    {State{Managed: true, CreateRequest: "pr_open"}, StatusRequested},
		"create awaits approval":       {State{Managed: true, CreateRequest: "awaiting_approval"}, StatusRequested},
		"create merged":                {State{Managed: true, CreateRequest: "merged"}, StatusProvisioning},
		"found in Git":                 {State{Managed: true}, StatusProvisioning},
		"deleted before it appeared":   {State{Managed: true, CreateRequest: "merged", DeleteMerged: true}, StatusDeleting},
		"a request of long ago":        {managed(State{EverObserved: true, CreateRequest: "failed", Observed: ready.Observed}), StatusReady},
		"delete merged, still running": {managed(State{EverObserved: true, DeleteMerged: true, Observed: ready.Observed}), StatusDeleting},
		"delete merged, gone":          {managed(State{EverObserved: true, DeleteMerged: true}), StatusDeleting},
		"gone":                         {managed(State{EverObserved: true}), StatusMissing},
		"terminating":                  {observed(agentpb.Phase_PHASE_TERMINATING), StatusDeleting},
		"pending":                      {observed(agentpb.Phase_PHASE_PENDING), StatusProvisioning},
		"provisioning":                 {observed(agentpb.Phase_PHASE_PROVISIONING), StatusProvisioning},
		"updating":                     {observed(agentpb.Phase_PHASE_UPDATING), StatusUpdating},
		"degraded":                     {observed(agentpb.Phase_PHASE_DEGRADED), StatusDegraded},
		"failed":                       {observed(agentpb.Phase_PHASE_FAILED), StatusFailed},
		"ready":                        {ready, StatusReady},
		"unknown phase":                {observed(99), StatusDegraded},
	} {
		assert.Equal(t, test.want, DeriveStatus(test.state), name)
	}
}

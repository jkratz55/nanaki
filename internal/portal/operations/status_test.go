package operations

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

func TestStatus_IsFinal(t *testing.T) {
	for status, want := range map[Status]bool{
		StatusQueued: false, StatusDispatched: false, StatusRunning: false,
		StatusSucceeded: true, StatusFailed: true, StatusTimedOut: true,
	} {
		assert.Equal(t, want, status.IsFinal(), status)
	}
}

func TestStatusOf(t *testing.T) {
	tests := []struct {
		status     agentpb.CommandResult_Status
		code       agentpb.CommandResult_ErrorCode
		wantStatus Status
		wantCode   string
	}{
		{agentpb.CommandResult_STATUS_SUCCEEDED, 0, StatusSucceeded, ""},
		{agentpb.CommandResult_STATUS_TIMED_OUT, 0, StatusTimedOut, ""},
		{agentpb.CommandResult_STATUS_FAILED, agentpb.CommandResult_ERROR_CODE_NO_MASTER, StatusFailed, "no_master"},
		{agentpb.CommandResult_STATUS_REJECTED, agentpb.CommandResult_ERROR_CODE_BUSY, StatusFailed, "busy"},
		{agentpb.CommandResult_STATUS_UNSPECIFIED, 0, StatusFailed, "internal"},
	}
	for _, tt := range tests {
		status, code := statusOf(&agentpb.CommandResult{Status: tt.status, ErrorCode: tt.code})
		assert.Equal(t, tt.wantStatus, status)
		if tt.wantCode == "" {
			assert.Nil(t, code)
			continue
		}
		assert.Equal(t, tt.wantCode, *code)
	}
}

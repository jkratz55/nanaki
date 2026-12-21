package engine

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

func TestOperation_IsMutating(t *testing.T) {
	for operation, want := range map[Operation]bool{
		OperationRestart:           true,
		OperationFlush:             true,
		OperationRotateCredentials: true,
		OperationDiagnostic:        false,
		OperationRevealCredentials: false,
	} {
		assert.Equal(t, want, operation.IsMutating(), operation)
	}
}

func TestSupportsDiagnostic(t *testing.T) {
	onlyRedis := []Diagnostic{DiagnosticLatency, DiagnosticMemoryDoctor, DiagnosticSentinel}

	for _, diagnostic := range Diagnostics(instancespec.EngineRedis) {
		assert.True(t, SupportsDiagnostic(instancespec.EngineRedis, diagnostic), diagnostic)
		assert.Equal(t, !slices.Contains(onlyRedis, diagnostic), SupportsDiagnostic(instancespec.EngineDragonfly, diagnostic), diagnostic)
	}
	assert.False(t, SupportsDiagnostic(instancespec.EngineRedis, "monitor"))
	assert.False(t, SupportsDiagnostic("valkey", DiagnosticInfo))
}

func TestSupportsOperation(t *testing.T) {
	tests := []struct {
		name      string
		kind      ResourceKind
		managed   bool
		operation Operation
		want      bool
	}{
		{"restart managed redis", KindRedisInstance, true, OperationRestart, true},
		{"rotate managed redis", KindRedisInstance, true, OperationRotateCredentials, true},
		{"rotate managed dragonfly", KindDragonfly, true, OperationRotateCredentials, true},
		{"rotate unmanaged dragonfly", KindDragonfly, false, OperationRotateCredentials, false},
		{"flush unmanaged redis", KindRedisHARelease, false, OperationFlush, true},
		{"reveal unmanaged redis", KindRedisHARelease, false, OperationRevealCredentials, true},
		{"rotate unmanaged redis", KindRedisHARelease, false, OperationRotateCredentials, false},
		{"unknown kind", "deployment", true, OperationRestart, false},
		{"unknown operation", KindRedisInstance, true, "shutdown", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, SupportsOperation(tt.kind, tt.managed, tt.operation))
		})
	}
}

func TestDiagnostics_ReturnsACopy(t *testing.T) {
	Diagnostics(instancespec.EngineRedis)[0] = "changed"

	assert.Equal(t, DiagnosticInfo, Diagnostics(instancespec.EngineRedis)[0])
}

func TestOperations_ReturnsACopy(t *testing.T) {
	Operations(KindRedisInstance)[0] = "changed"

	assert.Equal(t, OperationRestart, Operations(KindRedisInstance)[0])
}

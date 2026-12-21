package engine

import (
	"slices"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

// ResourceKind is the Kubernetes origin of an instance. The values are stored in
// the database and appear in the API.
type ResourceKind string

// Resource kinds.
const (
	KindRedisInstance  ResourceKind = "redis_instance"   // managed Redis
	KindRedisHARelease ResourceKind = "redis_ha_release" // an existing redis-ha Helm release
	KindDragonfly      ResourceKind = "dragonfly"        // any Dragonfly resource, managed or not
)

// Operation is something the Agent can do to an instance on request.
type Operation string

// Operations.
const (
	OperationRestart           Operation = "restart"
	OperationFlush             Operation = "flush"
	OperationDiagnostic        Operation = "diagnostic"
	OperationRevealCredentials Operation = "reveal_credentials" //nolint:gosec // The name of an operation, not a credential.
	OperationRotateCredentials Operation = "rotate_credentials" //nolint:gosec // The name of an operation, not a credential.
)

// IsMutating reports whether the operation affects the instance. At most one
// mutating operation runs per instance at a time.
func (o Operation) IsMutating() bool {
	return o == OperationRestart || o == OperationFlush || o == OperationRotateCredentials
}

// Diagnostic is a read-only inspection of an instance.
type Diagnostic string

// Diagnostics.
const (
	DiagnosticInfo         Diagnostic = "info"
	DiagnosticSlowlog      Diagnostic = "slowlog"
	DiagnosticLatency      Diagnostic = "latency"
	DiagnosticMemoryStats  Diagnostic = "memory_stats"
	DiagnosticMemoryDoctor Diagnostic = "memory_doctor"
	DiagnosticClientList   Diagnostic = "client_list"
	DiagnosticConfig       Diagnostic = "config"
	DiagnosticSentinel     Diagnostic = "sentinel"
	DiagnosticPing         Diagnostic = "ping"
	DiagnosticEvents       Diagnostic = "events"
	DiagnosticLogs         Diagnostic = "logs"
)

// diagnostics lists what each engine supports, in the order the UI shows it.
// Dragonfly has no LATENCY or MEMORY DOCTOR command and does not use Sentinel.
var diagnostics = map[instancespec.Engine][]Diagnostic{
	instancespec.EngineRedis: {
		DiagnosticInfo, DiagnosticSlowlog, DiagnosticLatency, DiagnosticMemoryStats, DiagnosticMemoryDoctor,
		DiagnosticClientList, DiagnosticConfig, DiagnosticSentinel, DiagnosticPing, DiagnosticEvents, DiagnosticLogs,
	},
	instancespec.EngineDragonfly: {
		DiagnosticInfo, DiagnosticSlowlog, DiagnosticMemoryStats, DiagnosticClientList, DiagnosticConfig,
		DiagnosticPing, DiagnosticEvents, DiagnosticLogs,
	},
}

// operations lists what can be done to each kind of resource.
var operations = map[ResourceKind][]Operation{
	KindRedisInstance: {
		OperationRestart, OperationFlush, OperationDiagnostic, OperationRevealCredentials, OperationRotateCredentials,
	},
	KindRedisHARelease: {
		OperationRestart, OperationFlush, OperationDiagnostic, OperationRevealCredentials,
	},
	KindDragonfly: {
		OperationRestart, OperationFlush, OperationDiagnostic, OperationRevealCredentials, OperationRotateCredentials,
	},
}

// Diagnostics returns the diagnostics an engine supports, in display order.
func Diagnostics(engine instancespec.Engine) []Diagnostic {
	return slices.Clone(diagnostics[engine])
}

// SupportsDiagnostic reports whether an engine supports a diagnostic.
func SupportsDiagnostic(engine instancespec.Engine, diagnostic Diagnostic) bool {
	return slices.Contains(diagnostics[engine], diagnostic)
}

// Operations returns the operations possible on a kind of resource. Some depend
// on more than the kind: use SupportsOperation for a particular instance.
func Operations(kind ResourceKind) []Operation {
	return slices.Clone(operations[kind])
}

// SupportsOperation reports whether an operation is possible on an instance.
// Passwords can be rotated only on managed instances, because Nanaki does not
// own the others' Secrets.
func SupportsOperation(kind ResourceKind, managed bool, operation Operation) bool {
	if operation == OperationRotateCredentials && !managed {
		return false
	}
	return slices.Contains(operations[kind], operation)
}

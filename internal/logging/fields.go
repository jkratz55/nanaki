package logging

import "go.uber.org/zap"

// Keys of the fields every line carries. They are set once, by New.
const (
	keyComponent = "component"
	keyVersion   = "version"
)

// The functions below are the only place their keys are spelled, so that one
// concept has one key in every binary and can be searched across all of them.

// RequestID identifies one HTTP request.
func RequestID(id string) zap.Field { return zap.String("request_id", id) }

// UserID identifies the Portal user on whose behalf the work is done.
func UserID(id string) zap.Field { return zap.String("user_id", id) }

// Cluster names the target cluster.
func Cluster(name string) zap.Field { return zap.String("cluster", name) }

// InstanceID is the Portal's identifier of an instance.
func InstanceID(id string) zap.Field { return zap.String("instance_id", id) }

// Instance identifies an instance by its Kubernetes namespace and name.
func Instance(namespace, name string) zap.Field {
	return zap.String("instance", namespace+"/"+name)
}

// Engine is "redis" or "dragonfly".
func Engine(engine string) zap.Field { return zap.String("engine", engine) }

// Pod names one pod of an instance.
func Pod(name string) zap.Field { return zap.String("pod", name) }

// ChangeID identifies a change request.
func ChangeID(id string) zap.Field { return zap.String("change_id", id) }

// OperationID identifies an operation.
func OperationID(id string) zap.Field { return zap.String("operation_id", id) }

// SessionID identifies one Agent process's session with the Portal.
func SessionID(id string) zap.Field { return zap.String("session_id", id) }

package commands

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

const (
	// serverTimeout limits connecting to a server, and each command.
	serverTimeout = 10 * time.Second
	// podTimeout is the limit if there are several pods. One that does not answer must leave
	// enough time for the others.
	podTimeout = 5 * time.Second
)

// servers finds the servers of an instance.
type servers struct {
	resolver Resolver
	askRoles func(ctx context.Context, target access.Access, timeout time.Duration) access.Roles
}

func newServers(resolver Resolver) servers {
	return servers{resolver: resolver, askRoles: access.AskRoles}
}

// resolve returns how to connect to an instance. An error is a failure.
func (s servers) resolve(ctx context.Context, instance *agentpb.Instance) (access.Access, error) {
	target, err := s.resolver.Resolve(ctx, instance)
	if errors.Is(err, access.ErrNoPassword) {
		return target, newFailure(agentpb.CommandResult_ERROR_CODE_NO_CREDENTIALS, "The Secret with the instance's password cannot be found.")
	}
	if err != nil {
		return target, newKubernetesFailure(err)
	}
	return target, nil
}

// findMaster returns the pod that is the master, or nil if that is not certain.
func (s servers) findMaster(ctx context.Context, target access.Access) *access.PodTarget {
	if target.Kind != agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY {
		return s.askRoles(ctx, target, podTimeout).Master
	}
	// The operator labels the master, and the server refuses if it is a replica.
	i := slices.IndexFunc(target.Pods, func(pod access.PodTarget) bool { return pod.Role == agentpb.Role_ROLE_MASTER })
	if i < 0 {
		return nil
	}
	return &target.Pods[i]
}

// explainServer says what the error of a Redis or Dragonfly server means.
func explainServer(err error) *failure {
	switch {
	case redisconn.IsUnsupported(err):
		return newFailure(agentpb.CommandResult_ERROR_CODE_COMMAND_DISABLED, "The instance has this command disabled.")
	case redisconn.IsInvalidDatabase(err):
		return newFailure(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, "The instance does not have this database.")
	case redisconn.IsReadOnly(err):
		return newFailure(agentpb.CommandResult_ERROR_CODE_NO_MASTER, "The master has just changed. Try again.")
	case redisconn.IsAuthError(err):
		return newFailure(agentpb.CommandResult_ERROR_CODE_AUTH_FAILED, "The instance does not accept the password in its Secret.")
	}
	if errors.Is(err, redisconn.ErrOversizedReply) {
		return newFailure(agentpb.CommandResult_ERROR_CODE_INTERNAL, "The instance's reply is too large.")
	}
	if errors.Is(err, redisconn.ErrUnexpectedReply) {
		return newFailure(agentpb.CommandResult_ERROR_CODE_INTERNAL, "This version of the Agent does not understand the instance's reply.")
	}
	if reply, ok := errors.AsType[redis.Error](err); ok {
		return newFailure(agentpb.CommandResult_ERROR_CODE_INTERNAL, "The instance has refused: %v", reply)
	}
	return newFailure(agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, "The instance does not answer: %v", err)
}

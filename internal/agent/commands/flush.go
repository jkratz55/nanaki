package commands

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

const (
	maxDatabase = 15
	// serverTimeout limits connecting to a server, and each command.
	serverTimeout = 10 * time.Second
)

// flusher deletes all keys of an instance, or of one of its databases (SPEC §11.8.2).
type flusher struct {
	resolver Resolver
	askRoles func(ctx context.Context, target access.Access, timeout time.Duration) access.Roles
}

func newFlusher(resolver Resolver) *flusher {
	return &flusher{resolver: resolver, askRoles: access.AskRoles}
}

// execute implements executor.
func (f *flusher) execute(ctx context.Context, work work) (map[string]any, error) {
	database := work.command.GetFlush().Db
	if database != nil && (*database < 0 || *database > maxDatabase) {
		return nil, newRejection(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, "The database must be from 0 to %d.", maxDatabase)
	}
	target, err := f.resolver.Resolve(ctx, work.instance)
	if errors.Is(err, access.ErrNoPassword) {
		return nil, newFailure(agentpb.CommandResult_ERROR_CODE_NO_CREDENTIALS, "The Secret with the instance's password cannot be found.")
	}
	if err != nil {
		return nil, newKubernetesFailure(err)
	}
	master := f.findMaster(ctx, target)
	if master == nil {
		return nil, newFailure(agentpb.CommandResult_ERROR_CODE_NO_MASTER, "The instance has no master at the moment.")
	}
	address := net.JoinHostPort(master.IP, strconv.Itoa(target.Port))
	keys, err := flush(ctx, redisconn.Options{Address: address, Passwords: target.Passwords(), Timeout: serverTimeout}, database)
	if err != nil {
		return nil, explainServer(err)
	}
	result := map[string]any{"masterPod": master.Name, "db": nil, "keysBefore": keys}
	if database != nil {
		result["db"] = *database
	}
	return result, nil
}

// findMaster returns the pod that is the master, or nil if that is not certain.
func (f *flusher) findMaster(ctx context.Context, target access.Access) *access.PodTarget {
	if target.Kind != agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY {
		return f.askRoles(ctx, target, serverTimeout).Master
	}
	// The operator labels the master, and the server refuses if it is a replica.
	i := slices.IndexFunc(target.Pods, func(pod access.PodTarget) bool { return pod.Role == agentpb.Role_ROLE_MASTER })
	if i < 0 {
		return nil
	}
	return &target.Pods[i]
}

// flush empties a database, or all of them if there is none given, and returns how many keys
// there were.
func flush(ctx context.Context, options redisconn.Options, database *int32) (keys int64, err error) {
	if database != nil {
		// The connection is opened with the database selected. A command SELECT of its own
		// could end up on another connection than the flush, which would then empty
		// database 0.
		options.DB = int(*database)
	}
	server, err := redisconn.Open(ctx, options)
	if err != nil {
		return 0, err
	}
	defer func() { _ = server.Close() }() // Everything has been answered.
	if database != nil {
		if keys, err = server.DBSize(ctx).Result(); err != nil {
			return 0, err
		}
		return keys, server.FlushDBAsync(ctx).Err()
	}
	info, err := redisconn.ReadInfo(ctx, server, "keyspace")
	if err != nil {
		return 0, err
	}
	return info.Keys(), server.FlushAllAsync(ctx).Err()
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
	if reply, ok := errors.AsType[redis.Error](err); ok {
		return newFailure(agentpb.CommandResult_ERROR_CODE_INTERNAL, "The instance has refused: %v", reply)
	}
	return newFailure(agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, "The instance does not answer: %v", err)
}

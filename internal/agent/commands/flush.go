package commands

import (
	"context"
	"net"
	"strconv"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

const maxDatabase = 15

// flusher deletes all keys of an instance, or of one of its databases (SPEC §11.8.2).
type flusher struct {
	servers
}

func newFlusher(resolver Resolver) *flusher {
	return &flusher{servers: newServers(resolver)}
}

// execute implements executor.
func (f *flusher) execute(ctx context.Context, work work) (output, error) {
	database := work.command.GetFlush().Db
	if database != nil && (*database < 0 || *database > maxDatabase) {
		return output{}, newRejection(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, "The database must be from 0 to %d.", maxDatabase)
	}
	target, err := f.resolve(ctx, work.instance)
	if err != nil {
		return output{}, err
	}
	master := f.findMaster(ctx, target)
	if master == nil {
		return output{}, newFailure(agentpb.CommandResult_ERROR_CODE_NO_MASTER, "The instance has no master at the moment.")
	}
	address := net.JoinHostPort(master.IP, strconv.Itoa(target.Port))
	keys, err := flush(ctx, redisconn.Options{Address: address, Passwords: target.Passwords(), Timeout: serverTimeout}, database)
	if err != nil {
		return output{}, explainServer(err)
	}
	result := map[string]any{"masterPod": master.Name, "db": nil, "keysBefore": keys}
	if database != nil {
		result["db"] = *database
	}
	return output{content: result}, nil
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

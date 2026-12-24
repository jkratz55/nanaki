package commands

import (
	"context"
	"errors"
	"net"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

const maxDatabase = 15

// flusher deletes all keys of an instance, or of one of its databases (SPEC §11.8.2).
type flusher struct {
	servers
	kubernetes client.Reader // asks the API server and not a cache
}

func newFlusher(resolver Resolver, kubernetes client.Reader) *flusher {
	return &flusher{servers: newServers(resolver), kubernetes: kubernetes}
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
	options := redisconn.Options{Address: address, Passwords: target.Passwords(), Timeout: serverTimeout}
	keys, err := flush(ctx, options, database, func() error { return f.confirm(ctx, work.instance.GetRef(), *master) })
	if refusal, isKnown := errors.AsType[*failure](err); isKnown {
		return output{}, refusal
	}
	if err != nil {
		return output{}, explainServer(err)
	}
	result := map[string]any{"masterPod": master.Name, "db": nil, "keysBefore": keys}
	if database != nil {
		result["db"] = *database
	}
	return output{content: result}, nil
}

// confirm makes sure that the address still belongs to the master of the instance. The
// inventory may be behind: if the pod has just been replaced, another instance may have got
// its address, and the admin port of Dragonfly lets anybody in.
func (f *flusher) confirm(ctx context.Context, ref *agentpb.InstanceRef, master access.PodTarget) error {
	name, resource, err := resourceOf(ref)
	if err != nil {
		return err
	}
	if err := requireSame(ctx, f.kubernetes, name, types.UID(ref.GetUid()), resource); err != nil {
		return newKubernetesFailure(err)
	}
	pod := &corev1.Pod{}
	err = f.kubernetes.Get(ctx, client.ObjectKey{Namespace: ref.GetNamespace(), Name: master.Name}, pod)
	if client.IgnoreNotFound(err) != nil {
		return newKubernetesFailure(err)
	}
	isDragonflyReplica := ref.GetKind() == agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY && pod.Labels[labelRole] != roleMaster
	if err != nil || !pod.DeletionTimestamp.IsZero() || pod.Status.PodIP != master.IP || isDragonflyReplica {
		return newFailure(agentpb.CommandResult_ERROR_CODE_NO_MASTER, "The master has just changed. Try again.")
	}
	return nil
}

// flush empties a database, or all of them if there is none given, and returns how many keys
// there were. It calls confirm once it is connected: as long as the pod that was meant has the
// address then, the connection leads to it.
func flush(ctx context.Context, options redisconn.Options, database *int32, confirm func() error) (keys int64, err error) {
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
	if err := confirm(); err != nil {
		return 0, err
	}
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

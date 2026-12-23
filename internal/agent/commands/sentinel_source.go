package commands

import (
	"context"
	"net"
	"strconv"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
)

// sentinelSource answers with what a Sentinel knows, whichever is the first to answer.
type sentinelSource struct {
	servers
}

func (s sentinelSource) ask(ctx context.Context, question question) (answer, error) {
	target, err := s.resolve(ctx, question.instance)
	if err != nil {
		return answer{}, err
	}
	err = newFailure(agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, "None of the instance's pods runs.")
	for _, pod := range target.Pods {
		var description sentinel.Description
		address := net.JoinHostPort(pod.IP, strconv.Itoa(target.SentinelPort))
		if description, err = describe(ctx, address, target.MasterGroup); err == nil {
			return answer{pod: pod.Name, data: map[string]any{
				"master": description.Master, "replicas": description.Replicas, "sentinels": description.Sentinels,
				"quorumOk": description.HasQuorum,
			}}, nil
		}
	}
	return answer{}, explainSentinel(err)
}

func describe(ctx context.Context, address, group string) (sentinel.Description, error) {
	connection, err := sentinel.Open(ctx, address, group, podTimeout)
	if err != nil {
		return sentinel.Description{}, err
	}
	defer func() { _ = connection.Close() }() // Everything has been answered.
	return connection.Describe(ctx)
}

// explainSentinel says what the error of the last Sentinel means.
func explainSentinel(err error) error {
	if redisconn.IsAuthError(err) {
		return newFailure(agentpb.CommandResult_ERROR_CODE_AUTH_FAILED, "The instance's Sentinels want a password, which Nanaki does not know.")
	}
	if failure := asFailure(err); failure.code != agentpb.CommandResult_ERROR_CODE_INTERNAL {
		return failure
	}
	return explainServer(err)
}

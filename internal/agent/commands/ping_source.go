package commands

import (
	"context"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

// pingSource answers with how fast each of the servers is.
type pingSource struct {
	servers
}

// pong is what is known about one pod.
type pong struct {
	Pod           string         `json:"pod"`
	Role          redisconn.Role `json:"role"` // empty if the pod does not answer
	Reachable     bool           `json:"reachable"`
	LatencyMicros *int64         `json:"latencyMicros"`
}

func (s pingSource) ask(ctx context.Context, question question) (answer, error) {
	target, err := s.resolve(ctx, question.instance)
	if err != nil {
		return answer{}, err
	}
	pods := []pong{}
	for _, pod := range question.instance.GetPods() {
		if pod.GetComponent() == agentpb.Component_COMPONENT_ENGINE {
			pods = append(pods, pong{Pod: pod.GetName()})
		}
	}
	var pinging sync.WaitGroup
	for i := range pods {
		at := slices.IndexFunc(target.Pods, func(pod access.PodTarget) bool { return pod.Name == pods[i].Pod })
		if at >= 0 { // Others have no address yet.
			pinging.Go(func() { ping(ctx, target, target.Pods[at], &pods[i]) })
		}
	}
	pinging.Wait()
	return answer{data: map[string]any{"pods": pods}}, nil
}

// ping completes what is known about a pod. Whatever keeps it from answering, it is not
// reachable.
func ping(ctx context.Context, target access.Access, pod access.PodTarget, result *pong) {
	server, err := redisconn.Open(ctx, redisconn.Options{
		Address: net.JoinHostPort(pod.IP, strconv.Itoa(target.Port)), Passwords: target.Passwords(), Timeout: podTimeout,
	})
	if err != nil {
		return
	}
	defer func() { _ = server.Close() }() // Everything has been answered.
	started := time.Now()                 // The connection exists already.
	if server.Ping(ctx).Err() != nil {
		return
	}
	result.Reachable, result.LatencyMicros = true, new(time.Since(started).Microseconds())
	if info, err := redisconn.ReadInfo(ctx, server, "replication"); err == nil {
		result.Role = info.Replication().Role
	}
}

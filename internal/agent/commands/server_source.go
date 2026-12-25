package commands

import (
	"context"
	"maps"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/instancespec"
)

const (
	defaultSlowlogEntries = 50
	maxClients            = 1000
	// maxDiagnosticBytes is enough for the list of some 40,000 clients.
	maxDiagnosticBytes = 16 << 20
)

// serverSource answers with what a single server says: the master, or the pod asked for.
type serverSource struct {
	servers
}

// serverReaders are the questions that a server answers.
var serverReaders = map[engine.Diagnostic]func(ctx context.Context, server *redis.Client, question question) (any, error){
	engine.DiagnosticInfo:         readInfo,
	engine.DiagnosticSlowlog:      readSlowlog,
	engine.DiagnosticLatency:      readLatency,
	engine.DiagnosticMemoryStats:  readMemoryStats,
	engine.DiagnosticMemoryDoctor: readMemoryDoctor,
	engine.DiagnosticClientList:   readClients,
	engine.DiagnosticConfig:       readConfig,
}

func (s serverSource) ask(ctx context.Context, question question) (answer, error) {
	read, ok := serverReaders[question.diagnostic]
	if !ok {
		return answer{}, newRejection(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, "This version of the Agent cannot do this.")
	}
	target, err := s.resolve(ctx, question.instance)
	if err != nil {
		return answer{}, err
	}
	pod, err := s.choose(ctx, target, question)
	if err != nil {
		return answer{}, err
	}
	server, err := redisconn.Open(ctx, redisconn.Options{
		Address: net.JoinHostPort(pod.IP, strconv.Itoa(target.Port)), Passwords: target.Passwords(), Timeout: serverTimeout,
		MaxReplyBytes: maxDiagnosticBytes,
	})
	if err != nil {
		return answer{}, explainServer(err)
	}
	defer func() { _ = server.Close() }() // Everything has been answered.
	data, err := read(ctx, server, question)
	if redisconn.IsUnsupported(err) {
		return answer{}, newFailure(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, "The instance does not have the command for this, or has it disabled.")
	}
	if err != nil {
		return answer{}, explainServer(err)
	}
	return answer{pod: pod.Name, data: data}, nil
}

// choose returns the pod asked for, or else the master.
func (s serverSource) choose(ctx context.Context, target access.Access, question question) (access.PodTarget, error) {
	if question.pod == nil {
		if master := s.findMaster(ctx, target); master != nil {
			return *master, nil
		}
		return access.PodTarget{}, newFailure(agentpb.CommandResult_ERROR_CODE_NO_MASTER, "The instance has no master at the moment. Choose a pod.")
	}
	i := slices.IndexFunc(target.Pods, func(pod access.PodTarget) bool { return pod.Name == question.pod.GetName() })
	if i < 0 {
		return access.PodTarget{}, newFailure(agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, "The pod %s does not run.", question.pod.GetName())
	}
	return target.Pods[i], nil
}

func readInfo(ctx context.Context, server *redis.Client, question question) (any, error) {
	sections := "everything"
	if engineOf(question.instance) == instancespec.EngineDragonfly {
		sections = "all" // It answers nothing to "everything".
	}
	text, err := server.Info(ctx, sections).Result()
	return map[string]any{"sections": redisconn.ParseInfo(text), "raw": text}, err
}

type slowlogEntry struct {
	ID             int64     `json:"id"`
	Timestamp      time.Time `json:"timestamp"`
	DurationMicros int64     `json:"durationMicros"`
	Command        []string  `json:"command"`
	ClientAddr     string    `json:"clientAddr"`
	ClientName     string    `json:"clientName"`
}

func readSlowlog(ctx context.Context, server *redis.Client, question question) (any, error) {
	count := defaultSlowlogEntries
	if question.params.Count != nil {
		count = *question.params.Count
	}
	commands, err := redisconn.ReadSlowLog(ctx, server, int64(count))
	if err != nil {
		return nil, err
	}
	entries := make([]slowlogEntry, len(commands))
	for i, command := range commands {
		entries[i] = slowlogEntry{
			ID: command.ID, Timestamp: command.Time, DurationMicros: command.Duration.Microseconds(), Command: command.Command,
			ClientAddr: command.ClientAddr, ClientName: command.ClientName,
		}
	}
	length, err := server.SlowLogLen(ctx).Result()
	return map[string]any{"length": length, "entries": entries}, err
}

type latencyEvent struct {
	Event     string    `json:"event"`
	Timestamp time.Time `json:"timestamp"`
	LatestMs  int64     `json:"latestMs"`
	MaxMs     int64     `json:"maxMs"`
}

type latencySample struct {
	Timestamp time.Time `json:"timestamp"`
	Ms        int64     `json:"ms"`
}

func readLatency(ctx context.Context, server *redis.Client, question question) (any, error) {
	latest, err := server.Latency(ctx).Result()
	if err != nil {
		return nil, err
	}
	events := make([]latencyEvent, len(latest))
	for i, event := range latest {
		events[i] = latencyEvent{
			Event: event.Name, Timestamp: event.Time.UTC(), LatestMs: event.Latest.Milliseconds(), MaxMs: event.Max.Milliseconds(),
		}
	}
	doctor, err := server.Do(ctx, "LATENCY", "DOCTOR").Text()
	if err != nil {
		return nil, err
	}
	result := map[string]any{"latest": events, "doctor": doctor, "history": nil}
	if question.params.Event == "" {
		return result, nil
	}
	history, err := redisconn.ReadLatencyHistory(ctx, server, question.params.Event)
	samples := make([]latencySample, len(history))
	for i, sample := range history {
		samples[i] = latencySample{Timestamp: sample.Time, Ms: sample.Latency.Milliseconds()}
	}
	result["history"] = samples
	return result, err
}

func readMemoryStats(ctx context.Context, server *redis.Client, _ question) (any, error) {
	stats, err := redisconn.ReadMemoryStats(ctx, server)
	return map[string]any{"stats": stats}, err
}

func readMemoryDoctor(ctx context.Context, server *redis.Client, _ question) (any, error) {
	report, err := server.Do(ctx, "MEMORY", "DOCTOR").Text()
	return map[string]any{"report": report}, err
}

func readClients(ctx context.Context, server *redis.Client, _ question) (any, error) {
	connected, err := redisconn.ReadClients(ctx, server)
	clients := make([]map[string]any, min(len(connected), maxClients))
	for i := range clients {
		clients[i] = describeClient(connected[i])
	}
	return map[string]any{"clients": clients, "total": len(connected)}, err
}

// describeClient gives the fields that every server has a type and a name of their own, and
// passes all others on.
func describeClient(client redisconn.ConnectedClient) map[string]any {
	fields := map[string]any{"id": "", "addr": "", "name": "", "cmd": "", "flags": ""}
	for key, value := range maps.All(client) {
		fields[key] = value
	}
	delete(fields, "age")
	delete(fields, "idle")
	number := func(key string) int { value, _ := strconv.Atoi(client[key]); return value }
	fields["ageSeconds"], fields["idleSeconds"], fields["db"] = number("age"), number("idle"), number("db")
	return fields
}

func readConfig(ctx context.Context, server *redis.Client, _ question) (any, error) {
	config, err := redisconn.ReadConfig(ctx, server)
	return map[string]any{"config": config}, err
}

package sampler

import (
	"time"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

// process identifies a running server. A server that is restarted counts from zero, and
// the run ID tells it from its predecessor even if the pod is the same.
type process struct {
	pod, runID string
}

// counters are the numbers in INFO that only ever grow while a server runs, or how much
// they have grown.
type counters struct {
	hits, misses, evicted, expired, rejected, netInput, netOutput, cpuSeconds float64
}

func newCounters(info redisconn.Info) counters {
	const stats, cpu = "stats", "cpu"
	// Redis includes the replication in the totals and Dragonfly does not. Without it, both
	// tell how much the clients send and receive.
	return counters{
		hits:       info.Float(stats, "keyspace_hits"),
		misses:     info.Float(stats, "keyspace_misses"),
		evicted:    info.Float(stats, "evicted_keys"),
		expired:    info.Float(stats, "expired_keys"),
		rejected:   info.Float(stats, "rejected_connections"), // -1 on Dragonfly, which never grows
		netInput:   info.Float(stats, "total_net_input_bytes") - info.Float(stats, "total_net_repl_input_bytes"),
		netOutput:  info.Float(stats, "total_net_output_bytes") - info.Float(stats, "total_net_repl_output_bytes"),
		cpuSeconds: info.Float(cpu, "used_cpu_sys") + info.Float(cpu, "used_cpu_user"),
	}
}

// since returns how much the counters have grown. CONFIG RESETSTAT sets some of them back,
// which counts as no growth.
func (c counters) since(previous counters) counters {
	grown := func(current, previous float64) float64 { return max(0, current-previous) }
	return counters{
		hits:       grown(c.hits, previous.hits),
		misses:     grown(c.misses, previous.misses),
		evicted:    grown(c.evicted, previous.evicted),
		expired:    grown(c.expired, previous.expired),
		rejected:   grown(c.rejected, previous.rejected),
		netInput:   grown(c.netInput, previous.netInput),
		netOutput:  grown(c.netOutput, previous.netOutput),
		cpuSeconds: grown(c.cpuSeconds, previous.cpuSeconds),
	}
}

// count is what a server had counted at some time.
type count struct {
	at       time.Time
	counters counters
}

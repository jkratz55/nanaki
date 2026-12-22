package sampler

import (
	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

// answer is what a pod has said about itself.
type answer struct {
	pod   access.PodTarget
	info  redisconn.Info
	count count
}

func (a answer) process() process {
	return process{pod: a.pod.Name, runID: a.info["server"]["run_id"]}
}

// findMaster returns the answer of the master, or nil. What the pods say about themselves
// is the latest news. Only if several claim to be the master, the one that is known as such
// counts.
func findMaster(answers []answer, known *access.PodTarget) *answer {
	var masters []*answer
	for i := range answers {
		if answers[i].info.Replication().Role == redisconn.RoleMaster {
			masters = append(masters, &answers[i])
		}
	}
	if len(masters) == 1 {
		return masters[0]
	}
	for _, master := range masters {
		if known != nil && master.pod.Name == known.Name && master.pod.IP == known.IP {
			return master
		}
	}
	return nil
}

// history is what the next sample of an instance has to be compared with.
type history struct {
	master process // empty if there was none
	counts map[process]count
}

// newHistory remembers the answers. A server that is not among them will count as new.
func newHistory(answers []answer, master *answer) history {
	h := history{counts: make(map[process]count, len(answers))}
	for _, a := range answers {
		h.counts[a.process()] = a.count
	}
	if master != nil {
		h.master = master.process()
	}
	return h
}

// summarize makes a sample of the answers of an instance's pods. Growth is computed for
// each server by itself and added up afterwards. The other way round, one server that was
// restarted would hide the traffic of all others.
func (h history) summarize(answers []answer, master *answer) *agentpb.MetricSample {
	sample := &agentpb.MetricSample{HitRate: -1, MaxReplicationLagBytes: -1}
	var hits, lookups float64
	for _, a := range answers {
		sample.ConnectedClients += clampUint32(a.info.Int("clients", "connected_clients"))
		sample.BlockedClients += clampUint32(a.info.Int("clients", "blocked_clients"))
		sample.OpsPerSec += max(0, a.info.Float("stats", "instantaneous_ops_per_sec"))
		previous, ok := h.counts[a.process()]
		seconds := a.count.at.Sub(previous.at).Seconds()
		if !ok || seconds <= 0 {
			continue
		}
		grown := a.count.counters.since(previous.counters)
		hits += grown.hits
		lookups += grown.hits + grown.misses
		sample.NetInputBytesPerSec += grown.netInput / seconds
		sample.NetOutputBytesPerSec += grown.netOutput / seconds
		sample.CpuCoresUsed += grown.cpuSeconds / seconds
		// The replicas repeat what the master does, so only the master counts here.
		if master != nil && a.process() == master.process() && a.process() == h.master {
			sample.EvictedKeysPerSec = grown.evicted / seconds
			sample.ExpiredKeysPerSec = grown.expired / seconds
			sample.RejectedConnectionsPerSec = grown.rejected / seconds
		}
	}
	if lookups > 0 {
		sample.HitRate = hits / lookups
	}
	if master != nil {
		sample.Reachable = true
		describeMaster(sample, master.info)
	}
	return sample
}

// describeMaster adds what only the master can say.
func describeMaster(sample *agentpb.MetricSample, info redisconn.Info) {
	const memory = "memory"
	sample.UsedMemoryBytes = clampUint64(info.Int(memory, "used_memory"))
	sample.MaxMemoryBytes = clampUint64(info.Int(memory, "maxmemory"))
	sample.RssBytes = clampUint64(info.Int(memory, "used_memory_rss"))
	sample.Keys = clampUint64(info.Keys())
	sample.ConnectedReplicas = clampUint32(info.Int("replication", "connected_slaves"))
	if lag, ok := info.ReplicationLag(); ok {
		sample.MaxReplicationLagBytes = lag
	}
	sample.MemFragmentationRatio = max(0, info.Float(memory, "mem_fragmentation_ratio"))
	if _, reported := info[memory]["mem_fragmentation_ratio"]; !reported && sample.GetUsedMemoryBytes() > 0 { // Dragonfly
		sample.MemFragmentationRatio = float64(sample.GetRssBytes()) / float64(sample.GetUsedMemoryBytes())
	}
}

// clampUint64 returns 0 for negative numbers, which stand for "not available".
func clampUint64(number int64) uint64 {
	return uint64(max(0, number))
}

func clampUint32(number int64) uint32 {
	return uint32(min(max(0, number), 1<<32-1))
}

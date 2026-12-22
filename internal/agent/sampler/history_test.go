package sampler

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/proto"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

var testStart = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// answerOf makes the answer of a pod whose counters all have the same value, except for the
// lookups, half of which are hits.
func answerOf(pod, runID, role string, after time.Duration, counted float64) answer {
	info := redisconn.ParseInfo(fmt.Sprintf("# Server\nrun_id:%s\n# Clients\nconnected_clients:3\nblocked_clients:1\n"+
		"# Memory\nused_memory:100\nmaxmemory:1000\nused_memory_rss:150\nmem_fragmentation_ratio:1.6\n"+
		"# Stats\ninstantaneous_ops_per_sec:7\n# Replication\nrole:%s\nconnected_slaves:2\n# Keyspace\ndb0:keys=5,expires=0\ndb3:keys=6,expires=0\n",
		runID, role))
	return answer{
		pod: access.PodTarget{Name: pod, IP: "ip-" + pod}, info: info,
		count: count{at: testStart.Add(after), counters: counters{
			hits: counted, misses: counted, evicted: counted, expired: counted, rejected: counted,
			netInput: counted, netOutput: counted, cpuSeconds: counted,
		}},
	}
}

func assertSample(t *testing.T, want, got *agentpb.MetricSample) {
	t.Helper()
	assert.True(t, proto.Equal(want, got), "want %v\n got %v", want, got)
}

func TestFindMaster(t *testing.T) {
	master, other, replica := answerOf("a", "1", "master", 0, 0), answerOf("b", "2", "master", 0, 0), answerOf("c", "3", "slave", 0, 0)
	assert.Nil(t, findMaster(nil, &master.pod))
	assert.Nil(t, findMaster([]answer{replica}, &replica.pod))
	assert.Equal(t, "a", findMaster([]answer{replica, master}, &replica.pod).pod.Name, "the pod itself knows it first")
	assert.Nil(t, findMaster([]answer{master, other}, nil))
	assert.Nil(t, findMaster([]answer{master, other, replica}, &replica.pod))
	assert.Equal(t, "b", findMaster([]answer{master, other}, &other.pod).pod.Name)
	assert.Nil(t, findMaster([]answer{master, other}, &access.PodTarget{Name: "b", IP: "its predecessor's"}))
}

func TestHistory_Summarize(t *testing.T) {
	first := []answer{answerOf("a", "1", "master", 0, 100), answerOf("b", "2", "slave", time.Second, 1000)}
	level := &agentpb.MetricSample{
		Reachable: true, UsedMemoryBytes: 100, MaxMemoryBytes: 1000, RssBytes: 150, ConnectedClients: 6, BlockedClients: 2,
		OpsPerSec: 14, HitRate: -1, Keys: 11, MaxReplicationLagBytes: -1, ConnectedReplicas: 2, MemFragmentationRatio: 1.6,
	}
	assertSample(t, level, history{}.summarize(first, &first[0]))

	// The master has counted 50 in 10 seconds and the replica 180 in 9.
	second := []answer{answerOf("a", "1", "master", 10*time.Second, 150), answerOf("b", "2", "slave", 10*time.Second, 1180)}
	known := newHistory(first, &first[0])
	want := proto.CloneOf(level)
	want.HitRate = 0.5
	want.EvictedKeysPerSec, want.ExpiredKeysPerSec, want.RejectedConnectionsPerSec = 5, 5, 5
	want.NetInputBytesPerSec, want.NetOutputBytesPerSec, want.CpuCoresUsed = 25, 25, 25
	assertSample(t, want, known.summarize(second, &second[0]))

	t.Run("another master", func(t *testing.T) {
		want := proto.CloneOf(want)
		want.EvictedKeysPerSec, want.ExpiredKeysPerSec, want.RejectedConnectionsPerSec = 0, 0, 0
		assertSample(t, want, known.summarize(second, &second[1]))
	})
	t.Run("no master", func(t *testing.T) {
		assertSample(t, &agentpb.MetricSample{
			ConnectedClients: 6, BlockedClients: 2, OpsPerSec: 14, HitRate: 0.5, MaxReplicationLagBytes: -1,
			NetInputBytesPerSec: 25, NetOutputBytesPerSec: 25, CpuCoresUsed: 25,
		}, known.summarize(second, nil))
	})
	t.Run("a server restarted", func(t *testing.T) {
		restarted := []answer{second[0], answerOf("b", "3", "slave", 10*time.Second, 2000)}
		sample := known.summarize(restarted, &restarted[0])
		assert.Equal(t, 5.0, sample.GetNetInputBytesPerSec(), "what the others have done still counts")
		assert.Equal(t, 5.0, sample.GetEvictedKeysPerSec())
	})
	t.Run("a server was unreachable", func(t *testing.T) {
		withoutReplica := newHistory(first[:1], &first[0])
		assert.Equal(t, 5.0, withoutReplica.summarize(second, &second[0]).GetNetInputBytesPerSec())
	})
	t.Run("counters were reset", func(t *testing.T) {
		reset := []answer{answerOf("a", "1", "master", 10*time.Second, 1), second[1]}
		sample := known.summarize(reset, &reset[0])
		assert.Equal(t, 20.0, sample.GetNetInputBytesPerSec())
		assert.Zero(t, sample.GetEvictedKeysPerSec())
	})
	t.Run("no time has passed", func(t *testing.T) {
		assertSample(t, level, known.summarize(first, &first[0]))
	})
}

func TestHistory_Summarize_ReadsRealServers(t *testing.T) {
	summarize := func(name string) *agentpb.MetricSample {
		answers := []answer{{info: fixture(t, name)}}
		return history{}.summarize(answers, &answers[0])
	}
	assertSample(t, &agentpb.MetricSample{
		Reachable: true, UsedMemoryBytes: 1709560, RssBytes: 26275840, ConnectedClients: 1, OpsPerSec: 2,
		HitRate: -1, Keys: 2, ConnectedReplicas: 1, MemFragmentationRatio: 15.56,
	}, summarize("redis-8.12-master"))
	assertSample(t, &agentpb.MetricSample{
		Reachable: true, UsedMemoryBytes: 565392, MaxMemoryBytes: 1 << 30, RssBytes: 18370560, ConnectedClients: 4, OpsPerSec: 2,
		HitRate: -1, Keys: 1, MaxReplicationLagBytes: -1, ConnectedReplicas: 1, MemFragmentationRatio: 18370560.0 / 565392,
	}, summarize("dragonfly-2.2-master"))
}

func TestHistory_Summarize_AcceptsNonsense(t *testing.T) {
	answers := []answer{{info: redisconn.ParseInfo("# Server\n# Clients\nconnected_clients:-1\nblocked_clients:99999999999\n" +
		"# Memory\nused_memory:-5\n# Stats\ninstantaneous_ops_per_sec:-1\n")}}
	assertSample(t, &agentpb.MetricSample{Reachable: true, BlockedClients: 1<<32 - 1, HitRate: -1, MaxReplicationLagBytes: -1},
		history{}.summarize(answers, &answers[0]))
}

package enginetest

import (
	"fmt"
	"strings"
	"testing"
)

// ReplicaSet is a group of Redis servers with one Sentinel each. The first
// server starts as the master.
type ReplicaSet struct {
	Password string
	// Servers and Sentinels are addresses the test can connect to, by ordinal.
	Servers   []string
	Sentinels []string
	// Announced are the hosts by which the group knows its own servers. As with
	// the redis-ha chart, they are not the addresses above.
	Announced []string
}

// StartReplicaSet runs a group of three until the test ends. Its Sentinels may
// need a few seconds to find each other. The name of the group is "mymaster".
//
// All processes share a container, because Sentinel reports addresses, and those
// of separate containers cannot be reached from outside Docker on every system.
func StartReplicaSet(t *testing.T) ReplicaSet {
	t.Helper()
	const size = 3
	set := ReplicaSet{Password: "first-password"}
	var script strings.Builder
	var ports []string
	for i := range size {
		announced := fmt.Sprintf("127.0.0.%d", i+1)
		set.Announced = append(set.Announced, announced)
		server, sentinel := 7000+i, 17000+i
		ports = append(ports, fmt.Sprintf("%d/tcp", server), fmt.Sprintf("%d/tcp", sentinel))
		fmt.Fprintf(&script, "mkdir -p /data/%d\nredis-server --dir /data/%d --port %d --save '' --requirepass %s --masterauth %s "+
			"--replica-announce-ip %s --replica-announce-port %d --repl-diskless-sync-delay 0",
			i, i, server, set.Password, set.Password, announced, server)
		if i > 0 {
			script.WriteString(" --replicaof 127.0.0.1 7000")
		}
		script.WriteString(" &\n")
		fmt.Fprintf(&script, "printf 'port %d\\nprotected-mode no\\nsentinel announce-ip %s\\nsentinel announce-port %d\\n"+
			"sentinel monitor mymaster 127.0.0.1 7000 2\\nsentinel auth-pass mymaster %s\\n"+
			"sentinel down-after-milliseconds mymaster 5000\\nsentinel failover-timeout mymaster 10000\\n' > /data/%d/sentinel.conf\n",
			sentinel, announced, sentinel, set.Password, i)
		fmt.Fprintf(&script, "redis-sentinel /data/%d/sentinel.conf &\n", i)
	}
	script.WriteString("wait\n")
	container := start(t, redisImage, []string{"sh", "-c", script.String()}, ports...)
	for i := range size {
		set.Servers = append(set.Servers, endpoint(t, container, ports[2*i]))
		set.Sentinels = append(set.Sentinels, endpoint(t, container, ports[2*i+1]))
	}
	return set
}

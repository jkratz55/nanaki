package sentinel

import (
	"context"
	"sync"
	"time"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
)

// Member is one pod of an instance, which runs a Redis server and a Sentinel.
type Member struct {
	Ordinal         int
	RedisAddress    string // host:port
	SentinelAddress string // host:port
	Leaving         bool   // its pod is about to be removed, so it must not become the master
}

// Cluster says how to reach the pods of an instance.
type Cluster struct {
	Members  []Member // the pods that exist and have an address
	Replicas int      // how many pods there should be; majorities are counted against this
	// Announced maps the hosts by which Sentinel knows the pods, which are not
	// those of the pods themselves, to ordinals.
	Announced map[string]int
	Group     string         // name of the group in Sentinel
	Passwords []secret.Value // see redisconn.Options
	Timeout   time.Duration  // for each pod
}

// View is what the pods of an instance say about their roles.
type View struct {
	// Servers has what each Redis server says about itself, by ordinal. A server
	// that could not be asked is missing.
	Servers map[int]redisconn.Replication
	// Elected is the pod that most Sentinels take for the master, or nil. It may
	// not answer, or not be the master any more.
	Elected *Member
	// Master is the pod that is the master beyond doubt, or nil: most Sentinels
	// name it, it says so itself, and no other pod does.
	Master *Member
	// MastersReported is the number of servers that call themselves master.
	// More than one means that writes are being accepted in two places.
	MastersReported int
}

// Address is where the pods of an instance reach one of its servers.
type Address struct {
	Host string
	Port string
}

// connector opens connections. Tests replace it.
type connector interface {
	openServer(ctx context.Context, cluster Cluster, member Member) (serverConnection, error)
	openSentinel(ctx context.Context, cluster Cluster, member Member) (sentinelConnection, error)
}

type serverConnection interface {
	Replication(ctx context.Context) (redisconn.Replication, error)
	PauseWrites(ctx context.Context, duration time.Duration) error
	ResumeWrites(ctx context.Context) error
	Follow(ctx context.Context, master Address) error
	PreventPromotion(ctx context.Context) error
	Close() error
}

type sentinelConnection interface {
	MasterAddress(ctx context.Context) (Address, error)
	StartFailover(ctx context.Context) error
	Priorities(ctx context.Context) (map[string]int, error)
	Membership(ctx context.Context) (Membership, error)
	Reset(ctx context.Context) error
	Close() error
}

// network is the connector that connects.
type network struct{}

func (network) openServer(ctx context.Context, cluster Cluster, member Member) (serverConnection, error) {
	client, err := redisconn.Open(ctx, redisconn.Options{
		Address: member.RedisAddress, Passwords: cluster.Passwords, Timeout: cluster.Timeout,
	})
	if err != nil {
		return nil, err
	}
	return server{client: client}, nil
}

func (network) openSentinel(ctx context.Context, cluster Cluster, member Member) (sentinelConnection, error) {
	return Open(ctx, member.SentinelAddress, cluster.Group, cluster.Timeout)
}

// Observe asks every pod for its role and every Sentinel for the master. A pod
// that does not answer is left out; it is not an error.
func Observe(ctx context.Context, cluster Cluster) View {
	return observe(ctx, network{}, cluster)
}

func observe(ctx context.Context, connect connector, cluster Cluster) View {
	servers := make([]redisconn.Replication, len(cluster.Members))
	var votes []int
	var group sync.WaitGroup
	for i, member := range cluster.Members {
		group.Go(func() { servers[i] = askServer(ctx, connect, cluster, member) })
	}
	group.Go(func() { votes = askSentinels(ctx, connect, cluster) })
	group.Wait()

	view := View{Servers: map[int]redisconn.Replication{}}
	for i, member := range cluster.Members {
		if servers[i].Role == "" {
			continue
		}
		view.Servers[member.Ordinal] = servers[i]
		if servers[i].Role == redisconn.RoleMaster {
			view.MastersReported++
		}
	}
	elected, ok := majority(votes, cluster.Replicas)
	if !ok {
		return view
	}
	for _, member := range cluster.Members {
		if member.Ordinal == elected {
			view.Elected = &member
		}
	}
	if view.MastersReported == 1 && view.Servers[elected].Role == redisconn.RoleMaster {
		view.Master = view.Elected
	}
	return view
}

func askServer(ctx context.Context, connect connector, cluster Cluster, member Member) redisconn.Replication {
	ctx, cancel := context.WithTimeout(ctx, cluster.Timeout)
	defer cancel()
	connection, err := connect.openServer(ctx, cluster, member)
	if err != nil {
		return redisconn.Replication{}
	}
	defer func() { _ = connection.Close() }() // Nothing was written.
	replication, err := connection.Replication(ctx)
	if err != nil {
		return redisconn.Replication{}
	}
	return replication
}

// askSentinels returns the ordinals of the masters the Sentinels name. Sentinels
// that do not answer, or name a host nobody knows, have no vote.
func askSentinels(ctx context.Context, connect connector, cluster Cluster) []int {
	var votes []int
	for _, address := range masterAddresses(ctx, connect, cluster) {
		if ordinal, known := cluster.Announced[address.Host]; known {
			votes = append(votes, ordinal)
		}
	}
	return votes
}

// masterAddresses returns what each Sentinel says, or zero values.
func masterAddresses(ctx context.Context, connect connector, cluster Cluster) []Address {
	addresses := make([]Address, len(cluster.Members))
	var group sync.WaitGroup
	for i, member := range cluster.Members {
		group.Go(func() { addresses[i] = askSentinel(ctx, connect, cluster, member) })
	}
	group.Wait()
	return addresses
}

func askSentinel(ctx context.Context, connect connector, cluster Cluster, member Member) Address {
	ctx, cancel := context.WithTimeout(ctx, cluster.Timeout)
	defer cancel()
	connection, err := connect.openSentinel(ctx, cluster, member)
	if err != nil {
		return Address{}
	}
	defer func() { _ = connection.Close() }() // Nothing was written.
	address, err := connection.MasterAddress(ctx)
	if err != nil {
		return Address{}
	}
	return address
}

// majority returns the ordinal named by more than half of the pods there should
// be, which is more than half of those that answered only if all did.
func majority(votes []int, replicas int) (ordinal int, ok bool) {
	counts := map[int]int{}
	for _, vote := range votes {
		counts[vote]++
		if counts[vote] > replicas/2 {
			return vote, true
		}
	}
	return 0, false
}

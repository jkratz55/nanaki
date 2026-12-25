package sentinel

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
)

// Connection is a connection to one Sentinel, about one group of servers. The
// caller must close it.
type Connection struct {
	client *redis.SentinelClient
	group  string
}

// Open connects to the Sentinel at address. Sentinels want no password.
func Open(ctx context.Context, address, group string, timeout time.Duration) (*Connection, error) {
	client := redis.NewSentinelClient(&redis.Options{
		Addr:                  address,
		Protocol:              2,
		Dialer:                redisconn.NewDialer(timeout, 0),
		DialTimeout:           timeout,
		ReadTimeout:           timeout,
		WriteTimeout:          timeout,
		ContextTimeoutEnabled: true,
		PoolSize:              1,
		MaxRetries:            -1,
		DialerRetries:         1, // see redisconn.Open
		DisableIdentity:       true,
		MaintNotificationsConfig: &maintnotifications.Config{
			Mode: maintnotifications.ModeDisabled,
		},
	})
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close() // It never connected, so there is nothing to lose.
		return nil, fmt.Errorf("connect to the Sentinel at %s: %w", address, err)
	}
	return &Connection{client: client, group: group}, nil
}

// MasterAddress returns the server this Sentinel believes to be the master.
func (c *Connection) MasterAddress(ctx context.Context) (Address, error) {
	address, err := c.client.GetMasterAddrByName(ctx, c.group).Result()
	if err != nil {
		return Address{}, fmt.Errorf("SENTINEL GET-MASTER-ADDR-BY-NAME: %w", err)
	}
	if len(address) != 2 {
		return Address{}, errors.New("the Sentinel does not know the group")
	}
	return Address{Host: address[0], Port: address[1]}, nil
}

// StartFailover asks the Sentinel to make a replica the master. It returns before
// that has happened.
func (c *Connection) StartFailover(ctx context.Context) error {
	err := c.client.Failover(ctx, c.group).Err()
	if redis.HasErrorPrefix(err, "INPROG") {
		return nil // Another failover is under way, which is just as good.
	}
	if err != nil {
		return fmt.Errorf("SENTINEL FAILOVER: %w", err)
	}
	return nil
}

// Priorities returns how willing the Sentinel is to promote each replica, by
// host. It never promotes one with priority 0. The Sentinel asks the replicas
// every ten seconds, so a change takes that long to show.
func (c *Connection) Priorities(ctx context.Context) (map[string]int, error) {
	replicas, err := c.client.Replicas(ctx, c.group).Result()
	if err != nil {
		return nil, fmt.Errorf("SENTINEL REPLICAS: %w", err)
	}
	priorities := map[string]int{}
	for _, replica := range replicas {
		if priorities[replica["ip"]], err = strconv.Atoi(replica["slave-priority"]); err != nil {
			return nil, fmt.Errorf("SENTINEL REPLICAS: %w", err)
		}
	}
	return priorities, nil
}

// Membership says how many other servers and Sentinels a Sentinel knows. It keeps
// counting those that were removed.
type Membership struct {
	Replicas       int
	OtherSentinels int
	Master         Address
	FailingOver    bool // the Sentinel is carrying out a failover
}

// Membership returns what the Sentinel knows about the group.
func (c *Connection) Membership(ctx context.Context) (Membership, error) {
	master, err := c.client.Master(ctx, c.group).Result()
	if err != nil {
		return Membership{}, fmt.Errorf("SENTINEL MASTER: %w", err)
	}
	replicas, err := strconv.Atoi(master["num-slaves"])
	if err != nil {
		return Membership{}, fmt.Errorf("SENTINEL MASTER: %w", err)
	}
	sentinels, err := strconv.Atoi(master["num-other-sentinels"])
	if err != nil {
		return Membership{}, fmt.Errorf("SENTINEL MASTER: %w", err)
	}
	return Membership{
		Replicas: replicas, OtherSentinels: sentinels,
		Master:      Address{Host: master["ip"], Port: master["port"]},
		FailingOver: strings.Contains(master["flags"], "failover_in_progress"),
	}, nil
}

// Description is everything a Sentinel knows about the group, by the names it uses.
type Description struct {
	Master    map[string]string
	Replicas  []map[string]string
	Sentinels []map[string]string // the others
	HasQuorum bool                // enough Sentinels are there to carry out a failover
}

// Describe returns everything the Sentinel knows about the group.
func (c *Connection) Describe(ctx context.Context) (Description, error) {
	var description Description
	var err error
	if description.Master, err = c.client.Master(ctx, c.group).Result(); err != nil {
		return description, fmt.Errorf("SENTINEL MASTER: %w", err)
	}
	if description.Replicas, err = c.client.Replicas(ctx, c.group).Result(); err != nil {
		return description, fmt.Errorf("SENTINEL REPLICAS: %w", err)
	}
	if description.Sentinels, err = c.client.Sentinels(ctx, c.group).Result(); err != nil {
		return description, fmt.Errorf("SENTINEL SENTINELS: %w", err)
	}
	err = c.client.CkQuorum(ctx, c.group).Err()
	if err != nil && !redis.HasErrorPrefix(err, "NOQUORUM") {
		return description, fmt.Errorf("SENTINEL CKQUORUM: %w", err)
	}
	description.HasQuorum = err == nil
	return description, nil
}

// Reset makes the Sentinel forget every replica and Sentinel and discover them
// again, which takes it a few seconds. It must not be carrying out a failover: it
// would take the old master for the master for ever, because it believes to know
// already what the others tell it.
func (c *Connection) Reset(ctx context.Context) error {
	if err := c.client.Reset(ctx, c.group).Err(); err != nil {
		return fmt.Errorf("SENTINEL RESET: %w", err)
	}
	return nil
}

// SetPassword changes the password the Sentinel uses to connect to the servers.
func (c *Connection) SetPassword(ctx context.Context, password secret.Value) error {
	if err := c.client.Set(ctx, c.group, "auth-pass", password.Reveal()).Err(); err != nil {
		return fmt.Errorf("SENTINEL SET auth-pass: %w", password.HideIn(err))
	}
	return nil
}

// Close closes the connection.
func (c *Connection) Close() error { return c.client.Close() }

// server is a connection to one Redis server.
type server struct {
	client *redis.Client
}

func (s server) Replication(ctx context.Context) (redisconn.Replication, error) {
	info, err := redisconn.ReadInfo(ctx, s.client, "replication")
	if err != nil {
		return redisconn.Replication{}, err
	}
	return info.Replication(), nil
}

// PauseWrites makes writing clients wait. The pause ends by itself.
func (s server) PauseWrites(ctx context.Context, duration time.Duration) error {
	if err := s.client.Do(ctx, "CLIENT", "PAUSE", duration.Milliseconds(), "WRITE").Err(); err != nil {
		return fmt.Errorf("CLIENT PAUSE: %w", err)
	}
	return nil
}

func (s server) ResumeWrites(ctx context.Context) error {
	return s.client.Do(ctx, "CLIENT", "UNPAUSE").Err()
}

// Follow makes the server a replica of another. Its writing clients, including
// those a pause holds back, get an error instead of an answer that is worth nothing.
func (s server) Follow(ctx context.Context, master Address) error {
	if err := s.client.Do(ctx, "REPLICAOF", master.Host, master.Port).Err(); err != nil {
		return fmt.Errorf("REPLICAOF: %w", err)
	}
	return nil
}

// PreventPromotion tells the Sentinels never to make this server the master. It
// lasts until the server is restarted.
func (s server) PreventPromotion(ctx context.Context) error {
	if err := s.client.ConfigSet(ctx, "replica-priority", "0").Err(); err != nil {
		return fmt.Errorf("CONFIG SET replica-priority: %w", err)
	}
	return nil
}

func (s server) Close() error { return s.client.Close() }

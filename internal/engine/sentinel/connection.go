package sentinel

import (
	"context"
	"errors"
	"fmt"
	"strconv"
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
		DialTimeout:           timeout,
		ReadTimeout:           timeout,
		WriteTimeout:          timeout,
		ContextTimeoutEnabled: true,
		PoolSize:              1,
		MaxRetries:            -1,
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

// MasterHost returns the host this Sentinel believes to be the master.
func (c *Connection) MasterHost(ctx context.Context) (string, error) {
	address, err := c.client.GetMasterAddrByName(ctx, c.group).Result()
	if err != nil {
		return "", fmt.Errorf("SENTINEL GET-MASTER-ADDR-BY-NAME: %w", err)
	}
	if len(address) != 2 {
		return "", errors.New("the Sentinel does not know the group")
	}
	return address[0], nil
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

// Membership says how many other servers and Sentinels a Sentinel knows. It keeps
// counting those that were removed.
type Membership struct {
	Replicas       int
	OtherSentinels int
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
	return Membership{Replicas: replicas, OtherSentinels: sentinels}, nil
}

// Reset makes the Sentinel forget every replica and Sentinel and discover them
// again, which takes it a few seconds.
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

func (s server) Close() error { return s.client.Close() }

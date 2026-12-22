package redisconn

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// SlowCommand is an entry of the slow log. Credentials are removed from Command.
type SlowCommand struct {
	ID         int64
	Time       time.Time
	Duration   time.Duration
	Command    []string
	ClientAddr string
	ClientName string
}

// ReadSlowLog returns the latest entries of the slow log, newest first.
func ReadSlowLog(ctx context.Context, client redis.Cmdable, count int64) ([]SlowCommand, error) {
	entries, err := client.SlowLogGet(ctx, count).Result()
	if err != nil {
		return nil, fmt.Errorf("SLOWLOG GET: %w", err)
	}
	result := make([]SlowCommand, len(entries))
	for i, entry := range entries {
		result[i] = SlowCommand{
			ID: entry.ID, Time: entry.Time.UTC(), Duration: entry.Duration, Command: RedactCommand(entry.Args),
			ClientAddr: entry.ClientAddr, ClientName: entry.ClientName,
		}
	}
	return result, nil
}

// ReadConfig returns the server's configuration without the keys that may hold a
// credential.
func ReadConfig(ctx context.Context, client redis.Cmdable) (map[string]string, error) {
	config, err := client.ConfigGet(ctx, "*").Result()
	if err != nil {
		return nil, fmt.Errorf("CONFIG GET: %w", err)
	}
	maps.DeleteFunc(config, func(key, _ string) bool { return IsSecretKey(key) })
	return config, nil
}

// ConnectedClient is a line of CLIENT LIST, by field name. The fields depend on
// the server.
type ConnectedClient map[string]string

// Idle returns how long the client has not sent anything.
func (c ConnectedClient) Idle() time.Duration {
	seconds, _ := strconv.Atoi(c["idle"])
	return time.Duration(seconds) * time.Second
}

// ReadClients returns the clients connected to the server, the most recently
// active ones first.
func ReadClients(ctx context.Context, client redis.Cmdable) ([]ConnectedClient, error) {
	text, err := client.ClientList(ctx).Result()
	if err != nil {
		return nil, fmt.Errorf("CLIENT LIST: %w", err)
	}
	clients := parseClientList(text)
	slices.SortStableFunc(clients, func(a, b ConnectedClient) int { return cmp.Compare(a.Idle(), b.Idle()) })
	return clients, nil
}

func parseClientList(text string) []ConnectedClient {
	var clients []ConnectedClient
	for line := range strings.Lines(text) {
		client := ConnectedClient{}
		for field := range strings.FieldsSeq(line) {
			if key, value, ok := strings.Cut(field, "="); ok {
				client[key] = value
			}
		}
		if len(client) > 0 {
			clients = append(clients, client)
		}
	}
	return clients
}

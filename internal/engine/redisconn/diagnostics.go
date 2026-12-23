package redisconn

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrUnexpectedReply means that a server's reply does not have the documented form.
var ErrUnexpectedReply = errors.New("the server's reply is not understood")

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

// LatencySample is a moment at which something took unusually long.
type LatencySample struct {
	Time    time.Time
	Latency time.Duration
}

// ReadLatencyHistory returns the latest samples of a latency event, oldest first. There are
// none for an event that has not occurred.
func ReadLatencyHistory(ctx context.Context, client *redis.Client, event string) ([]LatencySample, error) {
	reply, err := client.Do(ctx, "LATENCY", "HISTORY", event).Slice()
	if err != nil {
		return nil, fmt.Errorf("LATENCY HISTORY: %w", err)
	}
	samples := make([]LatencySample, len(reply))
	for i, entry := range reply {
		pair, _ := entry.([]any)
		if len(pair) != 2 {
			return nil, ErrUnexpectedReply
		}
		seconds, isTime := pair[0].(int64)
		milliseconds, isLatency := pair[1].(int64)
		if !isTime || !isLatency {
			return nil, ErrUnexpectedReply
		}
		samples[i] = LatencySample{Time: time.Unix(seconds, 0).UTC(), Latency: time.Duration(milliseconds) * time.Millisecond}
	}
	return samples, nil
}

// ReadMemoryStats returns what the server says about its use of memory: numbers, and maps
// of the same kind.
func ReadMemoryStats(ctx context.Context, client *redis.Client) (map[string]any, error) {
	reply, err := client.Do(ctx, "MEMORY", "STATS").Slice()
	if err != nil {
		return nil, fmt.Errorf("MEMORY STATS: %w", err)
	}
	stats, ok := parseStats(reply)
	if !ok {
		return nil, ErrUnexpectedReply
	}
	return stats, nil
}

// parseStats makes a map of a list of names and values.
func parseStats(reply []any) (stats map[string]any, ok bool) {
	if len(reply)%2 != 0 {
		return nil, false
	}
	stats = map[string]any{}
	for pair := range slices.Chunk(reply, 2) {
		name, isText := pair[0].(string)
		if !isText {
			return nil, false
		}
		switch value := pair[1].(type) {
		case []any: // for example about one database
			if stats[name], ok = parseStats(value); !ok {
				return nil, false
			}
		case string: // This is how fractions arrive.
			number, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
				stats[name] = value
			} else {
				stats[name] = number
			}
		default:
			stats[name] = value
		}
	}
	return stats, true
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

package redisconn

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/redis/go-redis/v9"
)

// Info is the parsed reply to INFO: section name, in lower case, to its keys.
// Servers differ in what they report, so a missing key reads as empty or zero.
type Info map[string]map[string]string

// ReadInfo runs INFO, limited to the given sections if there are any.
func ReadInfo(ctx context.Context, client redis.Cmdable, sections ...string) (Info, error) {
	text, err := client.Info(ctx, sections...).Result()
	if err != nil {
		return nil, fmt.Errorf("INFO: %w", err)
	}
	return ParseInfo(text), nil
}

// ParseInfo parses the reply to INFO. Lines it does not understand are skipped.
func ParseInfo(text string) Info {
	info := Info{}
	section := ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if name, isHeading := strings.CutPrefix(line, "# "); isHeading {
			// Redis writes "CPU" and Dragonfly "Cpu".
			section = strings.ToLower(name)
			info[section] = map[string]string{}
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if ok && section != "" {
			info[section][key] = value
		}
	}
	return info
}

// Int returns a whole number, or 0 if it is missing or something else.
func (i Info) Int(section, key string) int64 {
	value, err := strconv.ParseInt(i[section][key], 10, 64)
	if err != nil {
		return 0
	}
	return value
}

// Float returns a number, or 0 if it is missing or something else.
func (i Info) Float(section, key string) float64 {
	value, err := strconv.ParseFloat(i[section][key], 64)
	if err != nil {
		return 0
	}
	return value
}

// Keys returns the number of keys in all databases.
func (i Info) Keys() int64 {
	var total int64
	for _, database := range i["keyspace"] {
		for field := range strings.SplitSeq(database, ",") {
			if count, ok := strings.CutPrefix(field, "keys="); ok {
				number, _ := strconv.ParseInt(count, 10, 64)
				total += number
			}
		}
	}
	return total
}

// Replication reads the section "replication".
func (i Info) Replication() Replication {
	const section = "replication"
	switch i[section]["role"] {
	case "master":
		return Replication{Role: RoleMaster, Offset: i.Int(section, "master_repl_offset")}
	case "slave", "replica":
		return Replication{
			Role:   RoleReplica,
			LinkUp: i[section]["master_link_status"] == "up" && i.Int(section, "master_sync_in_progress") == 0,
			Offset: i.Int(section, "slave_repl_offset"),
		}
	default:
		return Replication{}
	}
}

// ReplicationLag returns how many bytes the slowest replica of a master is behind. Only
// Redis says so, and only of replicas that have finished their initial copy; ok is false
// if nothing is known.
func (i Info) ReplicationLag() (bytes int64, ok bool) {
	const section = "replication"
	written := i.Int(section, "master_repl_offset")
	for _, replica := range i[section] {
		// For example "slave0:ip=10.0.0.2,port=6379,state=online,offset=130,lag=0".
		if !strings.Contains(replica, ",state=online,") {
			continue
		}
		for field := range strings.SplitSeq(replica, ",") {
			text, isOffset := strings.CutPrefix(field, "offset=")
			if !isOffset {
				continue
			}
			if offset, err := strconv.ParseInt(text, 10, 64); err == nil {
				bytes, ok = max(bytes, written-offset), true
			}
		}
	}
	return bytes, ok
}

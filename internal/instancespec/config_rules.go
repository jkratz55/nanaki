package instancespec

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxConfigEntries     = 32
	maxConfigValueLength = 256
)

// Keys are lower case, so that the deny-list cannot be bypassed by spelling a
// key differently: Redis itself ignores case.
var (
	redisKeyPattern     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	dragonflyKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// denyList names the settings users may never change, because Nanaki sets them
// itself or because changing them breaks the deployment (SPEC §6.8).
type denyList struct {
	keys     []string
	prefixes []string
}

var (
	redisDenyList = denyList{
		keys: []string{
			"requirepass", "masterauth", "masteruser", "port", "bind", "dir", "dbfilename", "replicaof", "slaveof",
			"rename-command", "include", "loadmodule", "protected-mode", "maxmemory", "daemonize", "pidfile", "logfile",
			"unixsocket", "user", "aclfile",
			// Without these, a master that was replaced would go on accepting writes, which are lost. The
			// second pair are the old names, which Redis still understands.
			"min-replicas-to-write", "min-replicas-max-lag", "min-slaves-to-write", "min-slaves-max-lag",
		},
		prefixes: []string{"tls-", "sentinel"},
	}
	dragonflyDenyList = denyList{
		keys: []string{
			"requirepass", "port", "admin_port", "admin_nopass", "tls", "no_tls_on_admin_port", "dir", "dbfilename",
			"snapshot_cron", "proactor_threads", "num_shards", "maxmemory", "tiered_prefix", "cluster_mode", "replicaof",
			"primary_port_http_enabled", "memcached_port", "aclfile", "break_replication_on_master_restart",
			"alsologtostderr",
		},
		prefixes: []string{"tls_"},
	}
)

// contains reports whether key is denied.
func (d denyList) contains(key string) bool {
	return slices.Contains(d.keys, key) ||
		slices.ContainsFunc(d.prefixes, func(prefix string) bool { return strings.HasPrefix(key, prefix) })
}

// CheckConfigKey reports why key can never be a user setting of the engine, or
// nil. The allow-list cannot override it. The Controller also applies it, because
// a RedisInstance can be written by hand.
func CheckConfigKey(engine Engine, key string) error {
	pattern, denied := redisKeyPattern, redisDenyList
	if engine == EngineDragonfly {
		pattern, denied = dragonflyKeyPattern, dragonflyDenyList
	}
	if !pattern.MatchString(key) {
		return fmt.Errorf("%q is not a valid %s setting name", key, engine)
	}
	if denied.contains(key) {
		return fmt.Errorf("%q is managed by Nanaki and cannot be set", key)
	}
	return nil
}

// CheckConfigText reports why value is unsafe for any setting, or nil. Each
// setting becomes one line of a configuration file or one argument, and must not
// be able to start another. The file is also written as YAML on its way, which has
// more line breaks than "\n" and "\r": U+0085, U+2028 and U+2029.
func CheckConfigText(value string) error {
	if !utf8.ValidString(value) || strings.ContainsFunc(value, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	}) {
		return errors.New("must be a single line without control characters")
	}
	if utf8.RuneCountInString(value) > maxConfigValueLength {
		return fmt.Errorf("must be at most %d characters long", maxConfigValueLength)
	}
	return nil
}

// checkConfig applies rule V8 to every setting, in a stable order.
func checkConfig(c *check) {
	if len(c.spec.Config) > maxConfigEntries {
		c.add("config", CodeConfigTooManyEntries, "must have at most %d settings", maxConfigEntries)
		return
	}
	for _, key := range slices.Sorted(maps.Keys(c.spec.Config)) {
		checkConfigEntry(c, key, c.spec.Config[key])
	}
}

func checkConfigEntry(c *check, key, value string) {
	field := "config." + key
	if err := CheckConfigKey(c.spec.Engine, key); err != nil {
		c.add(field, CodeConfigKeyNotAllowed, "%s", err)
		return
	}
	if err := CheckConfigText(value); err != nil {
		c.add(field, CodeConfigValueInvalid, "%s", err)
		return
	}
	if c.existing != nil {
		if before, had := c.existing.Config[key]; had && before == value {
			return // Already in use: later changes to the allow-list do not matter.
		}
	}
	entry, exists := c.catalog.ConfigKey(c.spec.Engine, key)
	if !exists || entry.Status != StatusActive {
		c.add(field, CodeConfigKeyNotAllowed, "%q is not a setting that can be changed", key)
		return
	}
	if err := entry.Accepts(value); err != nil {
		c.add(field, CodeConfigValueInvalid, "%s", err)
	}
}

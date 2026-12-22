package config

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/jkratz55/nanaki/internal/configload"
	"github.com/jkratz55/nanaki/internal/logging"
)

// defaultTokenFile is where the Helm chart mounts the token.
const defaultTokenFile = "/var/run/secrets/nanaki/agent-token" //nolint:gosec // A path, not a token.

// Config is the content of the configuration file.
type Config struct {
	ClusterName     string          `koanf:"clusterName"` // as registered in the Portal
	Portal          PortalConfig    `koanf:"portal"`
	Ops             OpsConfig       `koanf:"ops"`
	WatchNamespaces []string        `koanf:"watchNamespaces"` // empty means all
	ClusterDomain   string          `koanf:"clusterDomain"`
	Discovery       DiscoveryConfig `koanf:"discovery"`
	Sampler         SamplerConfig   `koanf:"sampler"`
	Commands        CommandsConfig  `koanf:"commands"`
	Log             LogConfig       `koanf:"log"`
}

// PortalConfig says how to reach the Portal.
type PortalConfig struct {
	Address string `koanf:"address"` // host:port of the listener for Agents
	// TokenFile holds the cluster token. It is read for every connection, so that the
	// token can be replaced while the Agent runs.
	TokenFile string    `koanf:"tokenFile"`
	TLS       TLSConfig `koanf:"tls"`
}

// TLSConfig configures the connection to the Portal.
type TLSConfig struct {
	Enabled    bool   `koanf:"enabled"`
	CAFile     string `koanf:"caFile"`     // PEM bundle to trust instead of the system's
	ServerName string `koanf:"serverName"` // empty means the host in the address
}

// OpsConfig configures the listener for health checks and metrics.
type OpsConfig struct {
	Address string `koanf:"address"`
}

// DiscoveryConfig says which instances to look for that Nanaki does not manage.
type DiscoveryConfig struct {
	Dragonfly bool          `koanf:"dragonfly"`
	RedisHA   RedisHAConfig `koanf:"redisHA"`
}

// RedisHAConfig says how to recognise releases of the redis-ha chart.
type RedisHAConfig struct {
	Enabled        bool     `koanf:"enabled"`
	AppLabelValues []string `koanf:"appLabelValues"` // of the chart's label "app"
}

// SamplerConfig limits the collection of metrics.
type SamplerConfig struct {
	Concurrency int           `koanf:"concurrency"`
	PodTimeout  time.Duration `koanf:"podTimeout"`
}

// CommandsConfig limits the execution of commands. Results are kept so that a command
// that arrives twice is not run twice.
type CommandsConfig struct {
	Concurrency         int `koanf:"concurrency"`
	ResultCacheSize     int `koanf:"resultCacheSize"`
	ResultCacheMaxBytes int `koanf:"resultCacheMaxBytes"`
}

// LogConfig configures the log output.
type LogConfig struct {
	Level  string         `koanf:"level"`
	Format logging.Format `koanf:"format"`
}

// Default returns the configuration used where the file says nothing.
func Default() Config {
	return Config{
		Portal:        PortalConfig{TokenFile: defaultTokenFile, TLS: TLSConfig{Enabled: true}},
		Ops:           OpsConfig{Address: ":8081"},
		ClusterDomain: "cluster.local",
		Discovery:     DiscoveryConfig{Dragonfly: true, RedisHA: RedisHAConfig{Enabled: true, AppLabelValues: []string{"redis-ha"}}},
		Sampler:       SamplerConfig{Concurrency: 8, PodTimeout: 3 * time.Second},
		Commands:      CommandsConfig{Concurrency: 4, ResultCacheSize: 1000, ResultCacheMaxBytes: 16 << 20},
		Log:           LogConfig{Level: "info", Format: logging.FormatJSON},
	}
}

// Load reads the configuration file and the environment on top of Default.
func Load(file string, environ []string) (Config, error) {
	config, err := configload.Load(Default(), configload.Options{File: file, Environ: environ})
	if err != nil {
		return Config{}, err
	}
	if err := config.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return config, nil
}

func (c Config) validate() error {
	var problems []error
	require := func(ok bool, message string) {
		if !ok {
			problems = append(problems, errors.New(message))
		}
	}
	require(c.ClusterName != "", "clusterName is required")
	require(isHostPort(c.Portal.Address), "portal.address must be a host and a port, such as nanaki.example.com:443")
	require(c.Portal.TokenFile != "", "portal.tokenFile is required")
	require(c.Ops.Address != "", "ops.address is required")
	require(c.ClusterDomain != "", "clusterDomain is required")
	require(!slices.Contains(c.WatchNamespaces, ""), "watchNamespaces must not hold an empty name")
	require(!c.Discovery.RedisHA.Enabled || len(c.Discovery.RedisHA.AppLabelValues) > 0,
		"discovery.redisHA.appLabelValues must not be empty")
	require(c.Sampler.Concurrency > 0, "sampler.concurrency must be positive")
	require(c.Sampler.PodTimeout > 0, "sampler.podTimeout must be positive")
	require(c.Commands.Concurrency > 0, "commands.concurrency must be positive")
	require(c.Commands.ResultCacheSize > 0, "commands.resultCacheSize must be positive")
	require(c.Commands.ResultCacheMaxBytes > 0, "commands.resultCacheMaxBytes must be positive")
	return errors.Join(problems...)
}

func isHostPort(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	number, err := strconv.ParseUint(port, 10, 16)
	return err == nil && host != "" && number > 0
}

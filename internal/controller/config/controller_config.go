package config

import (
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/jkratz55/nanaki/internal/configload"
)

// ControllerConfig is the content of the configuration file.
type ControllerConfig struct {
	ClusterName     string             `koanf:"clusterName"`     // the identifier in the Portal
	WatchNamespaces []string           `koanf:"watchNamespaces"` // empty means all
	ClusterDomain   string             `koanf:"clusterDomain"`
	Redis           RedisConfig        `koanf:"redis"`
	Proxy           ProxyConfig        `koanf:"proxy"`
	ServiceMonitors ServiceMonitorMode `koanf:"serviceMonitors"`
	Rollout         RolloutConfig      `koanf:"rollout"`
	Credentials     CredentialsConfig  `koanf:"credentials"`
	KeyVault        KeyVaultConfig     `koanf:"keyVault"`
	TLS             TLSConfig          `koanf:"tls"`
}

// RedisConfig applies to the Redis pods of every instance.
type RedisConfig struct {
	HardAntiAffinity              bool            `koanf:"hardAntiAffinity"` // one Redis pod per node
	TerminationGracePeriodSeconds int64           `koanf:"terminationGracePeriodSeconds"`
	Sentinel                      ContainerConfig `koanf:"sentinel"`
	SplitBrainDetection           ContainerConfig `koanf:"splitBrainDetection"`
	Init                          ContainerConfig `koanf:"init"`
	Exporter                      ExporterConfig  `koanf:"exporter"`
}

// ContainerConfig sizes one of the containers beside Redis.
type ContainerConfig struct {
	Resources corev1.ResourceRequirements `koanf:"resources"`
}

// ExporterConfig configures the container that exports Redis metrics.
type ExporterConfig struct {
	Enabled   bool                        `koanf:"enabled"`
	Resources corev1.ResourceRequirements `koanf:"resources"`
}

// ProxyConfig applies to the HAProxy pods of every instance.
type ProxyConfig struct {
	HardAntiAffinity bool                        `koanf:"hardAntiAffinity"`
	Resources        corev1.ResourceRequirements `koanf:"resources"`
	MetricsEnabled   bool                        `koanf:"metricsEnabled"`
}

// ServiceMonitorMode says when Prometheus Operator ServiceMonitors are created.
type ServiceMonitorMode string

// Modes of ServiceMonitorMode.
const (
	ServiceMonitorsAuto     ServiceMonitorMode = "auto" // if the CRD is installed
	ServiceMonitorsEnabled  ServiceMonitorMode = "enabled"
	ServiceMonitorsDisabled ServiceMonitorMode = "disabled"
)

// RolloutConfig holds the time limits of pod replacement (SPEC §8.7).
type RolloutConfig struct {
	PodReadyTimeout    time.Duration `koanf:"podReadyTimeout"`
	FailoverTimeout    time.Duration `koanf:"failoverTimeout"`
	ClientPauseMs      int           `koanf:"clientPauseMs"`
	CatchUpTimeout     time.Duration `koanf:"catchUpTimeout"`
	StallRetryInterval time.Duration `koanf:"stallRetryInterval"`
}

// CredentialsConfig configures password rotation (SPEC §8.9).
type CredentialsConfig struct {
	RotationGracePeriod       time.Duration `koanf:"rotationGracePeriod"`
	DualPasswordCheckInterval time.Duration `koanf:"dualPasswordCheckInterval"`
}

// KeyVaultConfig configures publishing passwords to Azure Key Vault.
type KeyVaultConfig struct {
	Enabled        bool          `koanf:"enabled"`
	RequestTimeout time.Duration `koanf:"requestTimeout"`
}

// TLSConfig configures outbound HTTPS.
type TLSConfig struct {
	ExtraCAFile string `koanf:"extraCaFile"` // PEM bundle added to the system roots
}

// Default returns the configuration used where the file says nothing.
func Default() ControllerConfig {
	return ControllerConfig{
		ClusterDomain: "cluster.local",
		Redis: RedisConfig{
			HardAntiAffinity:              true,
			TerminationGracePeriodSeconds: 60,
			Sentinel:                      ContainerConfig{Resources: resources("50m", "64Mi", "128Mi")},
			SplitBrainDetection:           ContainerConfig{Resources: resources("20m", "32Mi", "64Mi")},
			Init:                          ContainerConfig{Resources: resources("50m", "64Mi", "128Mi")},
			Exporter:                      ExporterConfig{Enabled: true, Resources: resources("20m", "32Mi", "64Mi")},
		},
		Proxy: ProxyConfig{
			HardAntiAffinity: true,
			Resources:        resources("100m", "128Mi", "256Mi"),
			MetricsEnabled:   true,
		},
		ServiceMonitors: ServiceMonitorsAuto,
		Rollout: RolloutConfig{
			PodReadyTimeout:    10 * time.Minute,
			FailoverTimeout:    time.Minute,
			ClientPauseMs:      15000,
			CatchUpTimeout:     5 * time.Second,
			StallRetryInterval: 2 * time.Minute,
		},
		Credentials: CredentialsConfig{
			RotationGracePeriod:       15 * time.Minute,
			DualPasswordCheckInterval: 30 * time.Second,
		},
		KeyVault: KeyVaultConfig{Enabled: true, RequestTimeout: 15 * time.Second},
	}
}

// resources has no CPU limit, because throttling Sentinel or the proxy looks
// like an outage to its peers.
func resources(cpuRequest, memoryRequest, memoryLimit string) corev1.ResourceRequirements {
	return corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse(cpuRequest),
			corev1.ResourceMemory: resource.MustParse(memoryRequest),
		},
		Limits: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse(memoryLimit)},
	}
}

// Load reads the configuration file and the environment on top of Default.
func Load(file string, environ []string) (ControllerConfig, error) {
	config, err := configload.Load(Default(), configload.Options{File: file, Environ: environ})
	if err != nil {
		return ControllerConfig{}, err
	}
	if err := config.validate(); err != nil {
		return ControllerConfig{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return config, nil
}

func (c ControllerConfig) validate() error {
	var problems []error
	require := func(ok bool, message string) {
		if !ok {
			problems = append(problems, errors.New(message))
		}
	}
	require(c.ClusterName != "" || !c.KeyVault.Enabled,
		"clusterName must not be empty: it tells apart the secrets of clusters that share a Key Vault")
	require(c.ClusterDomain != "", "clusterDomain must not be empty")
	require(c.Redis.TerminationGracePeriodSeconds > 0, "redis.terminationGracePeriodSeconds must be positive")
	require(c.Rollout.ClientPauseMs >= 0, "rollout.clientPauseMs must not be negative")
	switch c.ServiceMonitors {
	case ServiceMonitorsAuto, ServiceMonitorsEnabled, ServiceMonitorsDisabled:
	default:
		require(false, "serviceMonitors must be auto, enabled or disabled")
	}
	for key, duration := range map[string]time.Duration{
		"rollout.podReadyTimeout":               c.Rollout.PodReadyTimeout,
		"rollout.failoverTimeout":               c.Rollout.FailoverTimeout,
		"rollout.catchUpTimeout":                c.Rollout.CatchUpTimeout,
		"rollout.stallRetryInterval":            c.Rollout.StallRetryInterval,
		"credentials.rotationGracePeriod":       c.Credentials.RotationGracePeriod,
		"credentials.dualPasswordCheckInterval": c.Credentials.DualPasswordCheckInterval,
		"keyVault.requestTimeout":               c.KeyVault.RequestTimeout,
	} {
		require(duration > 0, key+" must be positive")
	}
	return errors.Join(problems...)
}

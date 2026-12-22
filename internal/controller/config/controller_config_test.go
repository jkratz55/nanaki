package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "controller.yaml")
	require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	return file
}

func TestDefault_IsValid(t *testing.T) {
	config, err := Load("", nil)
	require.NoError(t, err)
	assert.Equal(t, Default(), config)
}

func TestLoad_OverlaysFileAndEnvironment(t *testing.T) {
	file := write(t, `
watchNamespaces: [redis, dragonfly]
redis:
  hardAntiAffinity: false
  sentinel:
    resources: {requests: {cpu: 10m}}
rollout: {podReadyTimeout: 3m}
`)
	config, err := Load(file, []string{"NANAKI_SERVICEMONITORS=disabled"})
	require.NoError(t, err)

	want := Default()
	want.WatchNamespaces = []string{"redis", "dragonfly"}
	want.Redis.HardAntiAffinity = false
	want.Rollout.PodReadyTimeout = 3 * time.Minute
	want.ServiceMonitors = ServiceMonitorsDisabled
	want.Redis.Sentinel = config.Redis.Sentinel
	assert.Equal(t, want, config)
	assert.Equal(t, "10m", config.Redis.Sentinel.Resources.Requests.Cpu().String())
	assert.Empty(t, config.Redis.Sentinel.Resources.Limits, "Kubernetes types are replaced whole")
}

func TestLoad_RefusesInvalidFiles(t *testing.T) {
	for name, tt := range map[string]struct{ content, want string }{
		"unknown key":     {"redis: {antiAffinity: true}", "antiAffinity"},
		"unknown mode":    {"serviceMonitors: maybe", "serviceMonitors must be"},
		"no cluster name": {`clusterDomain: ""`, "clusterDomain"},
		"zero timeout":    {"rollout: {failoverTimeout: 0s}", "rollout.failoverTimeout must be positive"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, tt.content), nil)
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

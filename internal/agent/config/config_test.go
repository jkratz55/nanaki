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
	file := filepath.Join(t.TempDir(), "agent.yaml")
	require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	return file
}

func TestLoad_OverlaysFileAndEnvironment(t *testing.T) {
	config, err := Load(write(t, `
clusterName: prod-east
portal: {address: "nanaki.example.com:443", tls: {caFile: /etc/ca.pem}}
sampler: {podTimeout: 5s}
`), []string{"NANAKI_WATCHNAMESPACES=redis,dragonfly", "NANAKI_PORTAL__TOKENFILE=/token"})

	require.NoError(t, err)
	want := Default()
	want.ClusterName = "prod-east"
	want.Portal = PortalConfig{Address: "nanaki.example.com:443", TokenFile: "/token", TLS: TLSConfig{Enabled: true, CAFile: "/etc/ca.pem"}}
	want.Sampler.PodTimeout = 5 * time.Second
	want.WatchNamespaces = []string{"redis", "dragonfly"}
	assert.Equal(t, want, config)
}

func TestLoad_ReportsEveryProblem(t *testing.T) {
	_, err := Load(write(t, `
portal: {address: nanaki.example.com, tokenFile: ""}
ops: {address: ""}
watchNamespaces: [""]
clusterDomain: ""
discovery: {redisHA: {appLabelValues: []}}
sampler: {concurrency: 0, podTimeout: 0s}
commands: {concurrency: 0, resultCacheSize: 0, resultCacheMaxBytes: 0}
`), nil)

	require.Error(t, err)
	for _, key := range []string{
		"clusterName", "portal.address", "portal.tokenFile", "ops.address", "watchNamespaces", "clusterDomain",
		"discovery.redisHA.appLabelValues", "sampler.concurrency", "sampler.podTimeout",
		"commands.concurrency", "commands.resultCacheSize", "commands.resultCacheMaxBytes",
	} {
		assert.ErrorContains(t, err, key)
	}
}

func TestLoad_RefusesUnknownKeys(t *testing.T) {
	_, err := Load(write(t, "cluster: prod-east"), nil)
	assert.ErrorContains(t, err, "cluster")
}

func TestIsHostPort(t *testing.T) {
	assert.True(t, isHostPort("nanaki.example.com:443"))
	assert.True(t, isHostPort("[::1]:9090"))
	for _, wrong := range []string{"", ":443", "host", "host:", "host:0", "host:https", "host:70000", "https://host:443"} {
		assert.False(t, isHostPort(wrong), wrong)
	}
}

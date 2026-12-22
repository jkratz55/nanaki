package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"
	"k8s.io/client-go/rest"

	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

// get returns the status, or 0 if nobody answers.
func get(t *testing.T, url string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body)
}

func TestServe_IsReadyWithoutThePortalAndStops(t *testing.T) {
	settings := config.Default()
	settings.ClusterName = "prod-east"
	settings.Portal.Address = "127.0.0.1:1"
	settings.Ops.Address = freeAddress(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	server := cluster{config: kubetest.StartServer(t), discover: func() (inventory.Capabilities, error) { return inventory.Capabilities{}, nil }}
	stopped := make(chan error, 1)
	go func() {
		stopped <- serve(ctx, settings, server, zap.NewAtomicLevel(), zaptest.NewLogger(t))
	}()

	base := "http://" + settings.Ops.Address
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		status, body := get(t, base+"/readyz")
		assert.Equal(c, http.StatusOK, status, body)
	}, 10*time.Second, 20*time.Millisecond)
	_, body := get(t, base+"/metrics")
	assert.Contains(t, body, "nanaki_agent_connected 0")
	assert.Contains(t, body, `nanaki_agent_instances{kind="redis_ha_release"} 0`)
	assert.Contains(t, body, "nanaki_agent_metrics_dropped_total 0")
	status, _ := get(t, base+"/loglevel")
	assert.Equal(t, http.StatusOK, status)

	stop()
	select {
	case err := <-stopped:
		assert.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
}

func TestServe_IsNotReadyWithoutAnAnswerOfTheAPIServer(t *testing.T) {
	answer := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-answer
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	settings := config.Default()
	settings.Ops.Address = freeAddress(t)
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() {
		stopped <- serve(ctx, settings, cluster{config: &rest.Config{Host: server.URL}}, zap.NewAtomicLevel(), zaptest.NewLogger(t))
	}()
	base := "http://" + settings.Ops.Address
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		status, _ := get(t, base+"/healthz")
		assert.Equal(c, http.StatusOK, status)
	}, 10*time.Second, 20*time.Millisecond)
	assert.Never(t, func() bool {
		status, _ := get(t, base+"/readyz")
		return status == http.StatusOK
	}, time.Second, 100*time.Millisecond, "the Portal would take all instances for removed")
	stop()
	close(answer) // client-go does not give up its first questions when it is told to stop.
	select {
	case err := <-stopped:
		t.Log("stopped", err)
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
}

func TestServe_ReportsThatThePortIsTaken(t *testing.T) {
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	settings := config.Default()
	settings.Ops.Address = listener.Addr().String()
	err = serve(t.Context(), settings, cluster{}, zap.NewAtomicLevel(), zaptest.NewLogger(t))
	assert.ErrorContains(t, err, "ops listener")
}

func TestNewHello(t *testing.T) {
	settings := config.Default()
	settings.ClusterName = "prod-east"
	settings.WatchNamespaces = []string{"redis"}
	for _, capabilities := range []inventory.Capabilities{
		{KubernetesVersion: "v1.37.0", RedisInstances: true}, {Dragonflies: true}, {Certificates: true},
	} {
		hello := newHello(settings, capabilities)
		assert.Equal(t, "prod-east", hello.GetClusterName())
		assert.NotEmpty(t, hello.GetAgentVersion())
		assert.Equal(t, capabilities.KubernetesVersion, hello.GetKubernetesVersion())
		assert.Equal(t, []string{"redis"}, hello.GetCapabilities().GetWatchNamespaces())
		assert.Equal(t, capabilities.RedisInstances, hello.GetCapabilities().GetRedisInstanceCrd())
		assert.Equal(t, capabilities.Dragonflies, hello.GetCapabilities().GetDragonflyCrd())
		assert.Equal(t, capabilities.Certificates, hello.GetCapabilities().GetCertManagerCrd())
	}
}

package enginetest

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	redisImage     = "public.ecr.aws/docker/library/redis:8.12.2-alpine"
	dragonflyImage = "docker.dragonflydb.io/dragonflydb/dragonfly:v2.2.1"
	startTimeout   = 30 * time.Second
)

// StartRedis runs a Redis server with extra command line arguments until the test
// ends, and returns its address.
func StartRedis(t *testing.T, arguments ...string) (address string) {
	t.Helper()
	command := append([]string{"redis-server", "--save", ""}, arguments...)
	container := start(t, redisImage, command, "6379/tcp")
	return endpoint(t, container, "6379/tcp")
}

// StartSentinel runs a Sentinel that knows no other, and returns its address. It watches a
// server that is not there, in the group "mymaster".
func StartSentinel(t *testing.T, quorum int) (address string) {
	t.Helper()
	script := fmt.Sprintf("printf 'port 26379\\nprotected-mode no\\nsentinel monitor mymaster 127.0.0.1 6379 %d\\n' > /data/sentinel.conf\n"+
		"exec redis-sentinel /data/sentinel.conf", quorum)
	return endpoint(t, start(t, redisImage, []string{"sh", "-c", script}, "26379/tcp"), "26379/tcp")
}

// StartDragonfly runs a Dragonfly server as the operator does, and returns the
// address clients use and that of the admin port, which wants no password.
func StartDragonfly(t *testing.T, password string) (clientAddress, adminAddress string) {
	t.Helper()
	container := start(t, dragonflyImage, []string{
		"dragonfly", "--logtostderr", "--proactor_threads=1", "--maxmemory=512mb",
		"--admin_port=9999", "--admin_nopass=true", "--requirepass=" + password,
	}, "6379/tcp", "9999/tcp")
	return endpoint(t, container, "6379/tcp"), endpoint(t, container, "9999/tcp")
}

func start(t *testing.T, image string, command []string, ports ...string) testcontainers.Container {
	t.Helper()
	listening := make([]wait.Strategy, len(ports))
	for i, port := range ports {
		listening[i] = wait.ForListeningPort(port)
	}
	container, err := testcontainers.Run(t.Context(), image,
		testcontainers.WithCmd(command...),
		testcontainers.WithExposedPorts(ports...),
		testcontainers.WithWaitStrategyAndDeadline(startTimeout, listening...),
	)
	t.Cleanup(func() {
		// The servers hold nothing worth a clean shutdown.
		if err := testcontainers.TerminateContainer(container, testcontainers.StopTimeout(0)); err != nil {
			t.Errorf("remove the container: %v", err)
		}
	})
	require.NoError(t, err)
	return container
}

func endpoint(t *testing.T, container testcontainers.Container, port string) string {
	t.Helper()
	host, err := container.Host(t.Context())
	require.NoError(t, err)
	mapped, err := container.MappedPort(t.Context(), port)
	require.NoError(t, err)
	return fmt.Sprintf("%s:%s", host, mapped.Port())
}

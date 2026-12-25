package enginetest

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	redisImage     = "public.ecr.aws/docker/library/redis:8.12.2-alpine"
	dragonflyImage = "docker.dragonflydb.io/dragonflydb/dragonfly:v2.2.1"
	startTimeout   = 30 * time.Second

	certificateFile = "/tls.crt"
	keyFile         = "/tls.key"
	redisConfFile   = "/redis.conf"
	fileMode        = 0o644 // The server is not root.
)

// StartRedis runs a Redis server with extra command line arguments until the test
// ends, and returns its address.
func StartRedis(t *testing.T, arguments ...string) (address string) {
	t.Helper()
	command := append([]string{"redis-server", "--save", ""}, arguments...)
	container := start(t, redisImage, command, []string{"6379/tcp"})
	return endpoint(t, container, "6379/tcp")
}

// StartRedisWithFile runs a Redis server with a configuration file until the test ends, and
// returns its address.
func StartRedisWithFile(t *testing.T, configuration string) (address string) {
	t.Helper()
	container := start(t, redisImage, []string{"redis-server", redisConfFile}, []string{"6379/tcp"},
		testcontainers.ContainerFile{Reader: strings.NewReader(configuration), ContainerFilePath: redisConfFile, FileMode: fileMode})
	return endpoint(t, container, "6379/tcp")
}

// RunScript runs a shell script in the image of Redis, as root and in a container of its own,
// and returns what it prints.
func RunScript(t *testing.T, script string) (output string) {
	t.Helper()
	const file = "/test.sh"
	container := start(t, redisImage, []string{"sleep", "300"}, nil,
		testcontainers.ContainerFile{Reader: strings.NewReader(script), ContainerFilePath: file, FileMode: fileMode})
	code, reader, err := container.Exec(t.Context(), []string{"sh", file}, exec.Multiplexed())
	require.NoError(t, err)
	printed, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.Zero(t, code, string(printed))
	return string(printed)
}

// StartSentinel runs a Sentinel that knows no other, and returns its address. It watches a
// server that is not there, in the group "mymaster".
func StartSentinel(t *testing.T, quorum int) (address string) {
	t.Helper()
	script := fmt.Sprintf("printf 'port 26379\\nprotected-mode no\\nsentinel monitor mymaster 127.0.0.1 6379 %d\\n' > /data/sentinel.conf\n"+
		"exec redis-sentinel /data/sentinel.conf", quorum)
	return endpoint(t, start(t, redisImage, []string{"sh", "-c", script}, []string{"26379/tcp"}), "26379/tcp")
}

// StartDragonfly runs a Dragonfly server as the operator does, with extra command line
// arguments, and returns the
// address clients use and that of the admin port, which wants no password.
func StartDragonfly(t *testing.T, password string, arguments ...string) (clientAddress, adminAddress string) {
	t.Helper()
	command := append([]string{
		"dragonfly", "--logtostderr", "--proactor_threads=1", "--maxmemory=512mb",
		"--admin_port=9999", "--admin_nopass=true", "--requirepass=" + password,
	}, arguments...)
	container := start(t, dragonflyImage, command, []string{"6379/tcp", "9999/tcp"})
	return endpoint(t, container, "6379/tcp"), endpoint(t, container, "9999/tcp")
}

// TLSDragonfly is a Dragonfly server whose clients use TLS.
type TLSDragonfly struct {
	ClientAddress, AdminAddress string
	container                   testcontainers.Container
}

// StartTLSDragonfly runs a Dragonfly server with a certificate, as the operator does.
func StartTLSDragonfly(t *testing.T, password string, certificate, key []byte) TLSDragonfly {
	t.Helper()
	container := start(t, dragonflyImage, []string{
		"dragonfly", "--logtostderr", "--proactor_threads=1", "--maxmemory=512mb", "--admin_port=9999", "--admin_nopass=true",
		"--requirepass=" + password, "--tls", "--no_tls_on_admin_port", "--tls_cert_file=" + certificateFile, "--tls_key_file=" + keyFile,
	}, []string{"6379/tcp", "9999/tcp"}, certificateFiles(certificate, key)...)
	return TLSDragonfly{ClientAddress: endpoint(t, container, "6379/tcp"), AdminAddress: endpoint(t, container, "9999/tcp"), container: container}
}

// Renew replaces the files with the certificate and its key. The server does not notice.
func (d TLSDragonfly) Renew(t *testing.T, certificate, key []byte) {
	t.Helper()
	require.NoError(t, d.container.CopyToContainer(t.Context(), certificate, certificateFile, fileMode))
	require.NoError(t, d.container.CopyToContainer(t.Context(), key, keyFile, fileMode))
}

func certificateFiles(certificate, key []byte) []testcontainers.ContainerFile {
	return []testcontainers.ContainerFile{
		{Reader: bytes.NewReader(certificate), ContainerFilePath: certificateFile, FileMode: fileMode},
		{Reader: bytes.NewReader(key), ContainerFilePath: keyFile, FileMode: fileMode},
	}
}

// start runs a container with extra files until the test ends.
func start(t *testing.T, image string, command, ports []string, files ...testcontainers.ContainerFile) testcontainers.Container {
	t.Helper()
	listening := make([]wait.Strategy, len(ports))
	for i, port := range ports {
		listening[i] = wait.ForListeningPort(port)
	}
	if len(ports) == 0 {
		listening = append(listening, wait.ForExec([]string{"true"})) // There has to be something to wait for.
	}
	container, err := testcontainers.Run(t.Context(), image,
		testcontainers.WithCmd(command...),
		testcontainers.WithExposedPorts(ports...),
		testcontainers.WithFiles(files...),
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

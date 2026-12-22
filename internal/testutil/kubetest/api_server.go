package kubetest

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

// kubernetesVersion matches the k8s.io libraries in go.mod.
const kubernetesVersion = "1.37.0"

// Start runs an API server with the given CRDs installed until the test ends,
// and returns a client for it. CRD paths are files or directories relative to the
// repository root.
//
// The client rejects unknown fields instead of dropping them, as Argo CD and
// kubectl do, so that a test notices a field the CRD does not define.
func Start(t *testing.T, scheme *kruntime.Scheme, crdPaths ...string) client.Client {
	t.Helper()
	return NewClient(t, StartServer(t, crdPaths...), scheme)
}

// NewClient returns a client like that of Start for a server that StartServer has started.
func NewClient(t *testing.T, config *rest.Config, scheme *kruntime.Scheme) client.Client {
	t.Helper()
	kubeClient, err := client.New(config, client.Options{Scheme: scheme})
	require.NoError(t, err)
	return client.WithFieldValidation(kubeClient, metav1.FieldValidationStrict)
}

// StartServer is Start for tests of code that makes its own clients.
func StartServer(t *testing.T, crdPaths ...string) *rest.Config {
	t.Helper()
	root := repositoryRoot(t)
	paths := make([]string, len(crdPaths))
	for i, path := range crdPaths {
		paths[i] = filepath.Join(root, path)
	}
	environment := &envtest.Environment{
		CRDDirectoryPaths:           paths,
		ErrorIfCRDPathMissing:       true,
		DownloadBinaryAssets:        true,
		DownloadBinaryAssetsVersion: "v" + kubernetesVersion,
		BinaryAssetsDirectory:       filepath.Join(root, "bin", "envtest"),
	}

	unlock := lockDownload(t, environment.BinaryAssetsDirectory)
	config, err := environment.Start()
	unlock()
	require.NoError(t, err, "start the test API server")
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Errorf("stop the test API server: %v", err)
		}
	})
	return config
}

// lockDownload lets only one process at a time download the binaries: "go test"
// runs packages in parallel, and two of them writing the same files would
// corrupt both. Once the binaries exist it does nothing. The caller must call the
// returned function.
func lockDownload(t *testing.T, directory string) (unlock func()) {
	t.Helper()
	platform := kubernetesVersion + "-" + runtime.GOOS + "-" + runtime.GOARCH
	if _, err := os.Stat(filepath.Join(directory, platform, "kube-apiserver")); err == nil {
		return func() {}
	}
	require.NoError(t, os.MkdirAll(directory, 0o750))
	file, err := os.OpenFile(filepath.Join(directory, ".lock"), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // Below the repository's own bin directory.
	require.NoError(t, err)
	require.NoError(t, syscall.Flock(int(file.Fd()), syscall.LOCK_EX))
	return func() {
		// Closing the file releases the lock.
		require.NoError(t, file.Close())
	}
}

// repositoryRoot finds the directory holding go.mod. Tests run in their
// package's directory, so relative paths would depend on the caller.
func repositoryRoot(t *testing.T) string {
	t.Helper()
	directory, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return directory
		}
		parent := filepath.Dir(directory)
		require.NotEqual(t, parent, directory, "no go.mod above the working directory")
		directory = parent
	}
}

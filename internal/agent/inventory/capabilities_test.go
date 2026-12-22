package inventory

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/version"
)

// fakeDiscovery serves one kind per group version, and fails for one group version.
type fakeDiscovery struct {
	kinds      map[string]string
	broken     string
	versionErr error
}

func (f fakeDiscovery) ServerVersion() (*version.Info, error) {
	return &version.Info{GitVersion: "v1.37.0"}, f.versionErr
}

func (f fakeDiscovery) ServerResourcesForGroupVersion(groupVersion string) (*metav1.APIResourceList, error) {
	if groupVersion == f.broken {
		return nil, errors.New("connection refused")
	}
	kind, ok := f.kinds[groupVersion]
	if !ok {
		return nil, apierrors.NewNotFound(schema.GroupResource{}, groupVersion)
	}
	return &metav1.APIResourceList{APIResources: []metav1.APIResource{{Kind: kind}}}, nil
}

const (
	nanakiAPI      = "nanaki.jkratz55.github.io/v1alpha1"
	dragonflyAPI   = "dragonflydb.io/v1alpha1"
	certManagerAPI = "cert-manager.io/v1"
)

func TestDiscoverCapabilities(t *testing.T) {
	tests := []struct {
		api, kind string
		want      Capabilities
	}{
		{nanakiAPI, "RedisInstance", Capabilities{KubernetesVersion: "v1.37.0", RedisInstances: true}},
		{dragonflyAPI, "Dragonfly", Capabilities{KubernetesVersion: "v1.37.0", Dragonflies: true}},
		{certManagerAPI, "Certificate", Capabilities{KubernetesVersion: "v1.37.0", Certificates: true}},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			found, err := DiscoverCapabilities(fakeDiscovery{kinds: map[string]string{tt.api: tt.kind}})
			require.NoError(t, err)
			assert.Equal(t, tt.want, found)
		})
	}
}

// An API server that fails must not look like a cluster without the CRDs.
func TestDiscoverCapabilities_ReportsErrors(t *testing.T) {
	for _, api := range []string{nanakiAPI, dragonflyAPI, certManagerAPI} {
		_, err := DiscoverCapabilities(fakeDiscovery{broken: api})
		assert.ErrorContains(t, err, "connection refused", api)
	}
	_, err := DiscoverCapabilities(fakeDiscovery{versionErr: errors.New("connection refused")})
	assert.ErrorContains(t, err, "get the Kubernetes version")
}

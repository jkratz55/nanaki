package chart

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

// fakeDiscovery serves one kind per group version.
type fakeDiscovery struct {
	kinds map[string]string
	err   error
}

func (f fakeDiscovery) ServerVersion() (*version.Info, error) {
	return &version.Info{GitVersion: "v1.37.0"}, nil
}

func (f fakeDiscovery) ServerResourcesForGroupVersion(groupVersion string) (*metav1.APIResourceList, error) {
	if f.err != nil {
		return nil, f.err
	}
	kind, ok := f.kinds[groupVersion]
	if !ok {
		return nil, apierrors.NewNotFound(schema.GroupResource{}, groupVersion)
	}
	return &metav1.APIResourceList{APIResources: []metav1.APIResource{{Kind: kind}}}, nil
}

func TestDiscoverCapabilities_LooksForKinds(t *testing.T) {
	found, err := DiscoverCapabilities(fakeDiscovery{kinds: map[string]string{
		"cert-manager.io/v1":       "Certificate",
		"monitoring.coreos.com/v1": "PrometheusRule",
	}})
	require.NoError(t, err)
	assert.Equal(t, Capabilities{KubeVersion: "v1.37.0", Certificates: true}, found)
}

// A failing API server must not look like a cluster without cert-manager.
func TestDiscoverCapabilities_ReportsErrors(t *testing.T) {
	_, err := DiscoverCapabilities(fakeDiscovery{err: errors.New("connection refused")})
	assert.ErrorContains(t, err, "connection refused")
}

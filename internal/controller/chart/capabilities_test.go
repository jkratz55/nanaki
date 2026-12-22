package chart

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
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

// changingDiscovery cannot be reached after the first hour. After the second,
// cert-manager is installed.
type changingDiscovery struct{ start time.Time }

func (d changingDiscovery) ServerVersion() (*version.Info, error) { return d.now().ServerVersion() }

func (d changingDiscovery) ServerResourcesForGroupVersion(groupVersion string) (*metav1.APIResourceList, error) {
	return d.now().ServerResourcesForGroupVersion(groupVersion)
}

func (d changingDiscovery) now() fakeDiscovery {
	switch elapsed := time.Since(d.start); {
	case elapsed <= time.Hour:
		return fakeDiscovery{}
	case elapsed <= 2*time.Hour:
		return fakeDiscovery{err: errors.New("connection refused")}
	default:
		return fakeDiscovery{kinds: map[string]string{"cert-manager.io/v1": "Certificate"}}
	}
}

func TestCapabilityMonitor_StopsOnlyForAChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		known := Capabilities{KubeVersion: "v1.37.0"}
		monitor := NewCapabilityMonitor(changingDiscovery{start: start}, known, 5*time.Minute, zaptest.NewLogger(t))
		assert.ErrorIs(t, monitor.Start(t.Context()), ErrCapabilitiesChanged)
		assert.Equal(t, 2*time.Hour+5*time.Minute, time.Since(start))
	})
}

func TestCapabilityMonitor_EndsWithTheController(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	monitor := NewCapabilityMonitor(fakeDiscovery{}, Capabilities{}, time.Hour, zaptest.NewLogger(t))
	assert.NoError(t, monitor.Start(ctx))
}

package chart

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/version"

	"github.com/jkratz55/nanaki/internal/foreignapi"
)

const serviceMonitorAPIVersion = "monitoring.coreos.com/v1"

// Capabilities is what the Controller needs to know about its cluster.
type Capabilities struct {
	KubeVersion     string // such as "v1.37.0"
	Certificates    bool   // cert-manager's CRDs are installed
	ServiceMonitors bool   // the Prometheus Operator's CRDs are installed
}

// discoveryClient is the part of client-go's discovery client used here.
type discoveryClient interface {
	ServerVersion() (*version.Info, error)
	ServerResourcesForGroupVersion(groupVersion string) (*metav1.APIResourceList, error)
}

// DiscoverCapabilities asks the API server.
func DiscoverCapabilities(client discoveryClient) (Capabilities, error) {
	server, err := client.ServerVersion()
	if err != nil {
		return Capabilities{}, fmt.Errorf("get the Kubernetes version: %w", err)
	}
	certificates, err := hasKind(client, foreignapi.CertificateGVK.GroupVersion().String(), foreignapi.CertificateGVK.Kind)
	if err != nil {
		return Capabilities{}, err
	}
	serviceMonitors, err := hasKind(client, serviceMonitorAPIVersion, "ServiceMonitor")
	if err != nil {
		return Capabilities{}, err
	}
	return Capabilities{KubeVersion: server.GitVersion, Certificates: certificates, ServiceMonitors: serviceMonitors}, nil
}

func hasKind(client discoveryClient, groupVersion, kind string) (bool, error) {
	resources, err := client.ServerResourcesForGroupVersion(groupVersion)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for %s in %s: %w", kind, groupVersion, err)
	}
	for _, resource := range resources.APIResources {
		if resource.Kind == kind {
			return true, nil
		}
	}
	return false, nil
}

// ErrCapabilitiesChanged is returned by CapabilityMonitor.Start.
var ErrCapabilitiesChanged = errors.New("the capabilities of the cluster have changed")

// CapabilityMonitor notices when Kubernetes was upgraded or cert-manager or the
// Prometheus Operator was installed or removed. Watches are set up once, so the
// Controller has to start again then.
type CapabilityMonitor struct {
	client   discoveryClient
	known    Capabilities
	interval time.Duration
	logger   *zap.Logger
}

// NewCapabilityMonitor returns a monitor that compares the cluster with known.
func NewCapabilityMonitor(client discoveryClient, known Capabilities, interval time.Duration, logger *zap.Logger) *CapabilityMonitor {
	return &CapabilityMonitor{client: client, known: known, interval: interval, logger: logger.Named("controller.capabilities")}
}

// Start checks regularly until ctx ends. It returns ErrCapabilitiesChanged as
// soon as there is a difference. An API server that does not answer is not one.
func (m *CapabilityMonitor) Start(ctx context.Context) error {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		current, err := DiscoverCapabilities(m.client)
		if err != nil {
			m.logger.Warn("cannot check the capabilities of the cluster", zap.Error(err))
			continue
		}
		if current != m.known {
			m.logger.Info("the capabilities of the cluster have changed", zap.Any("before", m.known), zap.Any("after", current))
			return ErrCapabilitiesChanged
		}
	}
}

// NeedLeaderElection makes the monitor run in every replica.
func (*CapabilityMonitor) NeedLeaderElection() bool { return false }

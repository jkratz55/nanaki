package chart

import (
	"fmt"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/version"

	"github.com/jkratz55/nanaki/internal/foreignapi"
)

var serviceMonitorGVK = schema.GroupVersionKind{Group: "monitoring.coreos.com", Version: "v1", Kind: "ServiceMonitor"}

// Capabilities is what the Controller needs to know about its cluster.
type Capabilities struct {
	KubeVersion     string // such as "v1.37.0"
	Certificates    bool   // cert-manager's CRDs are installed
	ServiceMonitors bool   // the Prometheus Operator's CRDs are installed
}

// discoveryClient is the part of client-go's discovery client used here.
type discoveryClient interface {
	foreignapi.ResourceLister
	ServerVersion() (*version.Info, error)
}

// DiscoverCapabilities asks the API server.
func DiscoverCapabilities(client discoveryClient) (Capabilities, error) {
	server, err := client.ServerVersion()
	if err != nil {
		return Capabilities{}, fmt.Errorf("get the Kubernetes version: %w", err)
	}
	certificates, err := foreignapi.HasKind(client, foreignapi.CertificateGVK)
	if err != nil {
		return Capabilities{}, err
	}
	serviceMonitors, err := foreignapi.HasKind(client, serviceMonitorGVK)
	if err != nil {
		return Capabilities{}, err
	}
	return Capabilities{KubeVersion: server.GitVersion, Certificates: certificates, ServiceMonitors: serviceMonitors}, nil
}

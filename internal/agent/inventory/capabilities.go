package inventory

import (
	"fmt"

	"k8s.io/apimachinery/pkg/version"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
)

// Capabilities is what the Agent needs to know about its cluster.
type Capabilities struct {
	KubernetesVersion string // such as "v1.37.0"
	RedisInstances    bool   // Nanaki's CRDs are installed
	Dragonflies       bool   // the Dragonfly operator's CRD is installed
	Certificates      bool   // cert-manager's CRDs are installed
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
	found := Capabilities{KubernetesVersion: server.GitVersion}
	if found.RedisInstances, err = foreignapi.HasKind(client, v1alpha1.GroupVersion.WithKind(v1alpha1.KindRedisInstance)); err != nil {
		return Capabilities{}, err
	}
	if found.Dragonflies, err = foreignapi.HasKind(client, foreignapi.DragonflyGVK); err != nil {
		return Capabilities{}, err
	}
	if found.Certificates, err = foreignapi.HasKind(client, foreignapi.CertificateGVK); err != nil {
		return Capabilities{}, err
	}
	return found, nil
}

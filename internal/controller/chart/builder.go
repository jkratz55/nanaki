package chart

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
)

// Builder builds the objects of instances. It is safe for concurrent use.
type Builder struct {
	chart         *Chart
	renderer      *Renderer
	postProcessor *PostProcessor
}

// NewBuilder returns a Builder that uses the embedded chart. controllerNamespace
// is the namespace the Controller itself runs in.
func NewBuilder(chart *Chart, controllerNamespace string) *Builder {
	return &Builder{
		chart:         chart,
		renderer:      NewRenderer(chart),
		postProcessor: NewPostProcessor(controllerNamespace),
	}
}

// ChartVersion is the version of the chart the objects are based on.
func (b *Builder) ChartVersion() string { return b.chart.Version() }

// Build returns every object the instance should consist of.
func (b *Builder) Build(ctx context.Context, in ValuesInput) ([]*unstructured.Unstructured, error) {
	chartValues, err := BuildValues(in)
	if err != nil {
		return nil, err
	}
	name := types.NamespacedName{Namespace: in.Instance.Namespace, Name: in.Instance.Name}
	capabilities := Capabilities{KubeVersion: in.KubeVersion, ServiceMonitors: in.ServiceMonitors}
	rendered, err := b.renderer.Render(ctx, name, chartValues, capabilities)
	if err != nil {
		return nil, err
	}
	return b.postProcessor.Process(rendered, in)
}

// BuildCertificate returns the instance's cert-manager Certificate by itself. It
// has to exist before the other objects can be built, because they contain what
// cert-manager issues.
func (b *Builder) BuildCertificate(instance *v1alpha1.RedisInstance, clusterDomain string) (*unstructured.Unstructured, error) {
	if instance.Spec.TLS == nil {
		return nil, fmt.Errorf("instance %s does not use TLS", instance.Name)
	}
	certificate, err := buildCertificate(instance, clusterDomain)
	if err != nil {
		return nil, err
	}
	adopt(certificate, instance)
	return certificate, nil
}

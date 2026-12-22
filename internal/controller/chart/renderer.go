package chart

import (
	"context"
	"fmt"
	"strings"

	"helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/engine"
	releaseutil "helm.sh/helm/v4/pkg/release/v1/util"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/yaml"
)

// Renderer runs the chart's templates. It uses Helm only as a template library:
// there is no release and nothing is installed.
type Renderer struct {
	chart *Chart
}

// NewRenderer returns a Renderer of chart.
func NewRenderer(chart *Chart) *Renderer {
	return &Renderer{chart: chart}
}

// Render returns the objects the chart consists of for one instance, in the
// order Helm would install them.
func (r *Renderer) Render(ctx context.Context, instance types.NamespacedName, chartValues map[string]any, capabilities Capabilities) ([]*unstructured.Unstructured, error) {
	helmCapabilities, err := toHelm(capabilities)
	if err != nil {
		return nil, err
	}
	release := common.ReleaseOptions{Name: instance.Name, Namespace: instance.Namespace, IsInstall: true, Revision: 1}
	renderValues, err := chartutil.ToRenderValues(r.chart.chart, chartValues, release, helmCapabilities)
	if err != nil {
		return nil, fmt.Errorf("prepare chart values: %w", err)
	}
	files, err := engine.Engine{}.RenderWithContext(ctx, r.chart.chart, renderValues)
	if err != nil {
		return nil, fmt.Errorf("render the chart: %w", err)
	}
	for path := range files {
		if strings.HasSuffix(path, "NOTES.txt") {
			delete(files, path)
		}
	}
	// The hooks are the chart's test pods.
	_, manifests, err := releaseutil.SortManifests(files, nil, releaseutil.InstallOrder)
	if err != nil {
		return nil, fmt.Errorf("split the rendered chart: %w", err)
	}
	return parse(manifests)
}

func parse(manifests []releaseutil.Manifest) ([]*unstructured.Unstructured, error) {
	objects := make([]*unstructured.Unstructured, 0, len(manifests))
	for _, manifest := range manifests {
		encoded, err := yaml.YAMLToJSON([]byte(manifest.Content))
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", manifest.Name, err)
		}
		if string(encoded) == "null" {
			continue
		}
		object := &unstructured.Unstructured{}
		if err := object.UnmarshalJSON(encoded); err != nil {
			return nil, fmt.Errorf("parse %s: %w", manifest.Name, err)
		}
		objects = append(objects, object)
	}
	return objects, nil
}

// toHelm describes the cluster to the templates. Helm's own defaults depend on
// how the binary was built and must not leak into the result.
func toHelm(capabilities Capabilities) (*common.Capabilities, error) {
	kubeVersion, err := common.ParseKubeVersion(capabilities.KubeVersion)
	if err != nil {
		return nil, fmt.Errorf("the cluster reports the version %q: %w", capabilities.KubeVersion, err)
	}
	result := common.DefaultCapabilities.Copy()
	result.KubeVersion = *kubeVersion
	result.APIVersions = common.VersionSet{"v1", "apps/v1", "policy/v1", "networking.k8s.io/v1"}
	if capabilities.ServiceMonitors {
		result.APIVersions = append(result.APIVersions, serviceMonitorGVK.GroupVersion().String())
	}
	return result, nil
}

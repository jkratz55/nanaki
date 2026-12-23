package charttest

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// Namespace and Release are where and as what the charts are installed.
const (
	Namespace = "nanaki-system"
	Release   = "nanaki"
)

// Objects are what a chart consists of.
type Objects []*unstructured.Unstructured

// Render renders the chart in a directory with one of its files in ci, and values that
// replace some of them. Everything in the chart has to be fine.
func Render(t *testing.T, directory, file string, values map[string]any) Objects {
	t.Helper()
	objects, err := TryRender(t, directory, file, values)
	require.NoError(t, err)
	return objects
}

// TryRender is Render for values that the chart may refuse.
func TryRender(t *testing.T, directory, file string, values map[string]any) (Objects, error) {
	t.Helper()
	chart, err := loader.LoadDir(directory)
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(directory, "ci", file)) //nolint:gosec // Only tests get here.
	require.NoError(t, err)
	var all map[string]any
	require.NoError(t, yaml.Unmarshal(content, &all))
	all = merge(all, values)
	release := common.ReleaseOptions{Name: Release, Namespace: Namespace, IsInstall: true, Revision: 1}
	renderValues, err := chartutil.ToRenderValues(chart, all, release, common.DefaultCapabilities.Copy())
	if err != nil {
		return nil, err
	}
	files, err := engine.Engine{Strict: true}.RenderWithContext(t.Context(), chart, renderValues)
	if err != nil {
		return nil, err
	}
	var objects Objects
	for name, rendered := range files {
		if strings.HasSuffix(name, "NOTES.txt") {
			require.NotContains(t, rendered, "<no value>")
			continue
		}
		objects = append(objects, Parse(t, name, rendered)...)
	}
	return objects, nil
}

// Parse returns the objects in a file with YAML. The name is for messages.
func Parse(t *testing.T, name, rendered string) Objects {
	t.Helper()
	var objects Objects
	reader := utilyaml.NewYAMLReader(bufio.NewReader(strings.NewReader(rendered)))
	for {
		document, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return objects
		}
		require.NoError(t, err, name)
		object := &unstructured.Unstructured{}
		// The same key twice is a mistake that Kubernetes would not notice.
		require.NoError(t, yaml.UnmarshalStrict(document, &object.Object), "%s:\n%s", name, document)
		if object.Object != nil {
			objects = append(objects, object)
		}
	}
}

// Get returns the only object of a kind with a name.
func (o Objects) Get(t *testing.T, kind, name string) *unstructured.Unstructured {
	t.Helper()
	found := o.OfKind(kind)
	found = slices.DeleteFunc(found, func(object *unstructured.Unstructured) bool { return object.GetName() != name })
	require.Len(t, found, 1, "%s %s", kind, name)
	return found[0]
}

// OfKind returns all objects of a kind.
func (o Objects) OfKind(kind string) Objects {
	return slices.DeleteFunc(slices.Clone(o), func(object *unstructured.Unstructured) bool { return object.GetKind() != kind })
}

// merge replaces values in depth.
func merge(into, from map[string]any) map[string]any {
	for key, value := range from {
		inner, isMap := value.(map[string]any)
		before, wasMap := into[key].(map[string]any)
		if isMap && wasMap {
			into[key] = merge(before, inner)
		} else {
			into[key] = value
		}
	}
	return into
}

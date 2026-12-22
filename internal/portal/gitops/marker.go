package gitops

import (
	"fmt"
	"path"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	markerFile = "_nanaki.yaml"
	markerName = "nanaki-fleet-marker"
)

// markerPath returns where the marker file of an instance's directory is.
func markerPath(instancePath string) string {
	return path.Join(path.Dir(instancePath), markerFile)
}

// marker returns the content of a marker file. It keeps the directory from getting empty,
// which would make Argo CD refuse to delete the last instance (SPEC §10.4).
func marker(cluster string, engine instancespec.Engine, namespace string) ([]byte, error) {
	document, err := yaml.Marshal(corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{
			Name: markerName, Namespace: namespace, Labels: map[string]string{naming.LabelManagedBy: naming.ManagedByNanaki},
		},
		Data: map[string]string{"cluster": cluster, "engine": string(engine)},
	})
	if err != nil {
		return nil, fmt.Errorf("write the marker file: %w", err)
	}
	return document, nil
}

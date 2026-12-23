package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const crd = `---
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  annotations:
    controller-gen.kubebuilder.io/version: v0.23.0
  name: things.example.com
spec:
  description: use {{ braces }} freely
`

func TestWrap_RendersTheCRDWithTheKeepAnnotation(t *testing.T) {
	wrapped, err := wrap(crd)
	require.NoError(t, err)

	want := strings.Replace(crd, "  annotations:\n", "  annotations:\n    helm.sh/resource-policy: keep\n    argocd.argoproj.io/sync-options: Prune=false,Delete=false\n", 1)
	assert.Equal(t, want, strings.TrimPrefix(render(t, wrapped, true), "\n"))
	assert.Empty(t, strings.TrimSpace(render(t, wrapped, false)), "crds.enabled=false renders nothing")
}

func TestWrap_FailsWithoutAnnotations(t *testing.T) {
	_, err := wrap("metadata:\n  name: things.example.com\n")

	require.ErrorContains(t, err, "keep annotation")
}

// render evaluates a template as Helm would. The templates use no functions
// beyond those of text/template, which Helm is built on.
func render(t *testing.T, source string, enabled bool) string {
	t.Helper()
	parsed, err := template.New("crd").Parse(source)
	require.NoError(t, err)
	var out strings.Builder
	values := map[string]any{"Values": map[string]any{"crds": map[string]any{"enabled": enabled}}}
	require.NoError(t, parsed.Execute(&out, values))
	return out.String()
}

// The checked-in templates must be what the current CRDs produce.
func TestWrap_MatchesTheChart(t *testing.T) {
	sources, err := filepath.Glob("../../api/crds/*.yaml")
	require.NoError(t, err)
	require.NotEmpty(t, sources)
	for _, source := range sources {
		content, err := os.ReadFile(source)
		require.NoError(t, err)
		want, err := wrap(string(content))
		require.NoError(t, err)
		got, err := os.ReadFile(filepath.Join("../../charts/nanaki-cluster/templates/crds", filepath.Base(source)))
		require.NoError(t, err)
		assert.Equal(t, want, string(got), "run \"make generate\"")
	}
}

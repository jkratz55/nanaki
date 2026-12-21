package v1alpha1_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
)

func TestInstanceCredential_IsValidatedByTheAPIServer(t *testing.T) {
	t.Parallel() // Most of the time goes into starting an API server.
	kube := startAPIServer(t)

	t.Run("accepts the example of SPEC 9.3 and fills in defaults", func(t *testing.T) {
		credential := exampleInstanceCredential(t)
		require.NoError(t, kube.Create(t.Context(), credential))
		assert.EqualValues(t, 32, credential.Spec.PasswordLength)
	})

	t.Run("refuses a chosen Secret name", func(t *testing.T) {
		manifest := &unstructured.Unstructured{}
		readExample(t, "testdata/instancecredential.yaml", &manifest.Object)
		manifest.SetName("chosen")
		require.NoError(t, unstructured.SetNestedField(manifest.Object, "someone-elses-credentials", "spec", "secretName"))
		require.ErrorContains(t, kube.Create(t.Context(), manifest), `unknown field "spec.secretName"`)
	})

	t.Run("creating", func(t *testing.T) { testInstanceCredentialCreation(t, kube) })
	t.Run("updating", func(t *testing.T) { testInstanceCredentialUpdates(t, kube) })
}

func testInstanceCredentialCreation(t *testing.T, kube client.Client) {
	type spec = v1alpha1.InstanceCredentialSpec
	tests := []struct {
		name   string
		change func(*spec)
		want   string
	}{
		{"unknown engine", func(s *spec) { s.Engine = "valkey" }, "spec.engine"},
		{"no instance", func(s *spec) { s.InstanceName = "" }, "spec.instanceName"},
		{"short password", func(s *spec) { s.PasswordLength = 23 }, "spec.passwordLength"},
		{"long password", func(s *spec) { s.PasswordLength = 129 }, "spec.passwordLength"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			credential := exampleInstanceCredential(t)
			credential.Name = fmt.Sprintf("create-%d", i)
			tt.change(&credential.Spec)
			assertOutcome(t, kube.Create(t.Context(), credential), tt.want)
		})
	}
}

func testInstanceCredentialUpdates(t *testing.T, kube client.Client) {
	type spec = v1alpha1.InstanceCredentialSpec
	tests := []struct {
		name   string
		change func(*spec)
		want   string // "" when accepted
	}{
		{"engine changes", func(s *spec) { s.Engine = "redis" }, "engine is immutable"},
		{"instance changes", func(s *spec) { s.InstanceName = "other" }, "instanceName is immutable"},
		{"vault secret moves", func(s *spec) { s.KeyVault.SecretName = "elsewhere" }, ""},
		{"publication stops", func(s *spec) { s.KeyVault = nil }, ""},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			credential := exampleInstanceCredential(t)
			credential.Name = fmt.Sprintf("update-%d", i)
			require.NoError(t, kube.Create(t.Context(), credential))
			tt.change(&credential.Spec)
			assertOutcome(t, kube.Update(t.Context(), credential), tt.want)
		})
	}
}

func exampleInstanceCredential(t *testing.T) *v1alpha1.InstanceCredential {
	t.Helper()
	credential := &v1alpha1.InstanceCredential{}
	readExample(t, "testdata/instancecredential.yaml", credential)
	return credential
}

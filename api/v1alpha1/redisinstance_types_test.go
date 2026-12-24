package v1alpha1_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

func TestRedisInstance_IsValidatedByTheAPIServer(t *testing.T) {
	t.Parallel() // Most of the time goes into starting an API server.
	kube := startAPIServer(t)

	t.Run("accepts the example of SPEC 7.1", func(t *testing.T) {
		instance := exampleRedisInstance(t)
		require.NoError(t, kube.Create(t.Context(), instance))
		assert.Equal(t, v1alpha1.DeletionPolicyDelete, instance.Spec.Credentials.KeyVault.DeletionPolicy)
	})

	t.Run("accepts the minimum and fills in defaults", func(t *testing.T) {
		instance := exampleRedisInstance(t)
		instance.Name = "minimal"
		instance.Spec = v1alpha1.RedisInstanceSpec{
			Image: "redis:8", Version: "8", Replicas: 3,
			Resources:   corev1.ResourceRequirements{Limits: memory("1Gi")},
			Persistence: v1alpha1.PersistenceSpec{Size: resource.MustParse("2Gi"), StorageClassName: "fast"},
		}
		require.NoError(t, kube.Create(t.Context(), instance))
		assert.EqualValues(t, 75, instance.Spec.MaxMemoryPercent)
	})

	t.Run("creating", func(t *testing.T) { testRedisInstanceCreation(t, kube) })
	t.Run("updating", func(t *testing.T) { testRedisInstanceUpdates(t, kube) })
}

// testRedisInstanceCreation breaks one rule at a time.
func testRedisInstanceCreation(t *testing.T, kube client.Client) {
	tooManySettings := map[string]v1alpha1.ConfigValue{}
	for i := range 33 {
		tooManySettings[fmt.Sprintf("setting-%d", i)] = "1"
	}
	type spec = v1alpha1.RedisInstanceSpec
	tests := []struct {
		name   string
		change func(*spec)
		want   string // "" when accepted
	}{
		{"registry with a port", func(s *spec) { s.Image = "localhost:5000/library/redis:8.12.2" }, ""},
		{"image without a tag", func(s *spec) { s.Image = "redis" }, "spec.image"},
		{"registry port but no tag", func(s *spec) { s.Image = "localhost:5000/redis" }, "spec.image"},
		{"image digest", func(s *spec) { s.Image = "redis@sha256:" + strings.Repeat("a", 64) }, "spec.image"},
		{"even replicas", func(s *spec) { s.Replicas = 4 }, "replicas must be odd"},
		{"too few replicas", func(s *spec) { s.Replicas = 1 }, "spec.replicas"},
		{"too many replicas", func(s *spec) { s.Replicas = 9 }, "spec.replicas"},
		{"no memory limit", func(s *spec) { s.Resources.Limits = nil }, "a memory limit is required"},
		{"zero memory limit", func(s *spec) {
			s.Resources = corev1.ResourceRequirements{Limits: memory("0")}
		}, "the memory limit must be positive"},
		{"request above the limit", func(s *spec) {
			s.Resources = corev1.ResourceRequirements{Requests: memory("2Gi"), Limits: memory("1Gi")}
		}, "the memory request cannot exceed the memory limit"},
		{"request below the limit", func(s *spec) {
			s.Resources = corev1.ResourceRequirements{Requests: memory("512Mi"), Limits: memory("1Gi")}
		}, ""},
		{"too large a share for maxmemory", func(s *spec) { s.MaxMemoryPercent = 96 }, "spec.maxMemoryPercent"},
		{"too small a share for maxmemory", func(s *spec) { s.MaxMemoryPercent = 9 }, "spec.maxMemoryPercent"},
		{"setting with capitals", func(s *spec) { s.Config = map[string]v1alpha1.ConfigValue{"RequirePass": "x"} }, "config keys must be"},
		{"setting name with a line break", func(s *spec) {
			s.Config = map[string]v1alpha1.ConfigValue{"timeout 0\nrequirepass": "x"}
		}, "config keys must be"},
		{"setting value with a line feed", func(s *spec) {
			s.Config = map[string]v1alpha1.ConfigValue{"timeout": "0\nrequirepass hacked"}
		}, "spec.config.timeout"},
		{"setting value with a carriage return", func(s *spec) {
			s.Config = map[string]v1alpha1.ConfigValue{"timeout": "0\rrequirepass hacked"}
		}, "spec.config.timeout"},
		{"setting value with a next line character", func(s *spec) {
			s.Config = map[string]v1alpha1.ConfigValue{"timeout": "0\u0085requirepass hacked"}
		}, "spec.config.timeout"},
		{"setting value with a line separator", func(s *spec) {
			s.Config = map[string]v1alpha1.ConfigValue{"timeout": "0\u2028requirepass hacked"}
		}, "spec.config.timeout"},
		{"setting value with other letters", func(s *spec) {
			s.Config = map[string]v1alpha1.ConfigValue{"syslog-ident": "caf\u00e9 \u20ac"}
		}, ""},
		{"long setting value", func(s *spec) {
			s.Config = map[string]v1alpha1.ConfigValue{"timeout": v1alpha1.ConfigValue(strings.Repeat("1", 257))}
		}, "spec.config.timeout"},
		{"longest setting value", func(s *spec) {
			s.Config = map[string]v1alpha1.ConfigValue{"timeout": v1alpha1.ConfigValue(strings.Repeat("1", 256))}
		}, ""},
		{"too many settings", func(s *spec) { s.Config = tooManySettings }, "spec.config"},
		{"no storage class", func(s *spec) { s.Persistence.StorageClassName = "" }, "spec.persistence.storageClassName"},
		{"unknown issuer kind", func(s *spec) { s.TLS.IssuerRef.Kind = "Vault" }, "spec.tls.issuerRef.kind"},
		{"single proxy", func(s *spec) { s.Proxy.Replicas = new(int32(1)) }, "spec.proxy.replicas"},
		{"vault without https", func(s *spec) {
			s.Credentials.KeyVault.VaultURL = "http://kv-platform-prod.vault.azure.net"
		}, "spec.credentials.keyVault.vaultUrl"},
		{"vault secret starting with a digit", func(s *spec) {
			s.Credentials.KeyVault.SecretName = "1-orders"
		}, "spec.credentials.keyVault.secretName"},
		{"unknown deletion policy", func(s *spec) {
			s.Credentials.KeyVault.DeletionPolicy = "Keep"
		}, "spec.credentials.keyVault.deletionPolicy"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instance := exampleRedisInstance(t)
			instance.Name = fmt.Sprintf("create-%d", i)
			tt.change(&instance.Spec)
			assertOutcome(t, kube.Create(t.Context(), instance), tt.want)
		})
	}
}

// testRedisInstanceUpdates checks the rules that compare old and new values.
func testRedisInstanceUpdates(t *testing.T, kube client.Client) {
	type spec = v1alpha1.RedisInstanceSpec
	tests := []struct {
		name   string
		change func(*spec)
		want   string // "" when accepted
	}{
		{"volume grows", func(s *spec) { s.Persistence.Size = resource.MustParse("16Gi") }, ""},
		{"same size in other units", func(s *spec) { s.Persistence.Size = resource.MustParse("8192Mi") }, ""},
		{"volume shrinks", func(s *spec) { s.Persistence.Size = resource.MustParse("4Gi") }, "size cannot be reduced"},
		{"storage class changes", func(s *spec) { s.Persistence.StorageClassName = "slow" }, "storageClassName is immutable"},
		{"version upgrade", func(s *spec) { s.Image, s.Version = "redis:8.14.0", "8.14.0" }, ""},
		{"TLS is switched off", func(s *spec) { s.TLS = nil }, ""},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instance := exampleRedisInstance(t)
			instance.Name = fmt.Sprintf("update-%d", i)
			require.NoError(t, kube.Create(t.Context(), instance))
			tt.change(&instance.Spec)
			assertOutcome(t, kube.Update(t.Context(), instance), tt.want)
		})
	}
}

// startAPIServer runs an API server with Nanaki's CRDs and namespaces.
func startAPIServer(t *testing.T) client.Client {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, v1alpha1.AddToScheme(scheme))
	kube := kubetest.Start(t, scheme, "api/crds")
	for _, name := range []string{"redis", "dragonfly"} {
		namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}
		require.NoError(t, kube.Create(t.Context(), namespace))
	}
	return kube
}

func exampleRedisInstance(t *testing.T) *v1alpha1.RedisInstance {
	t.Helper()
	instance := &v1alpha1.RedisInstance{}
	readExample(t, "testdata/redisinstance.yaml", instance)
	return instance
}

// readExample decodes a manifest strictly, so that the examples cannot contain
// fields the Go types lack.
func readExample(t *testing.T, path string, into any) {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, yaml.UnmarshalStrict(content, into))
}

// assertOutcome checks that a request succeeded, or failed for the right reason.
func assertOutcome(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		require.NoError(t, err)
		return
	}
	require.ErrorContains(t, err, want)
}

func memory(quantity string) corev1.ResourceList {
	return corev1.ResourceList{corev1.ResourceMemory: resource.MustParse(quantity)}
}

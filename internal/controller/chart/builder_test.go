package chart

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

// Review the differences before committing updated files (SPEC §8.16).
var update = flag.Bool("update", false, "rewrite the golden files")

func newBuilder(t *testing.T) *Builder {
	t.Helper()
	chart, err := Load()
	require.NoError(t, err)
	return NewBuilder(chart, "nanaki-system")
}

// inputFor completes an instance to a ValuesInput, as the reconciler would.
func inputFor(t *testing.T, instance *v1alpha1.RedisInstance) ValuesInput {
	t.Helper()
	in := ValuesInput{
		Instance: instance, Config: config.Default(),
		CredentialsSecret:    naming.CredentialsSecret(instance.Name),
		FinalizedCredVersion: 1, AcceptedCredVersion: 1,
		EffectiveStorage: instance.Spec.Persistence.Size,
		KubeVersion:      "v1.37.0",
	}
	if in.tls() {
		in.Certificate = servingCertificate(t, "test certificate\n", "test key\n")
	}
	return in
}

func TestBuilder_Build_MatchesGoldenFiles(t *testing.T) {
	tests := map[string]struct {
		instance        *v1alpha1.RedisInstance
		serviceMonitors bool
	}{
		"minimal":          {instance: redistest.NewInstance()},
		"tls":              {instance: redistest.NewInstance(redistest.WithTLS, redistest.WithNetworkPolicy)},
		"service-monitors": {instance: redistest.NewInstance(), serviceMonitors: true},
		"five-replicas": {instance: redistest.NewInstance(func(i *v1alpha1.RedisInstance) {
			i.Spec.Replicas = 5
		})},
		"custom-config": {instance: redistest.NewInstance(func(i *v1alpha1.RedisInstance) {
			i.Spec.Config = map[string]v1alpha1.ConfigValue{
				"maxmemory-policy": "allkeys-lfu", "notify-keyspace-events": "", "hz": "20", "client-output-buffer-limit": "normal 0 0 0",
			}
			i.Spec.Scheduling = &v1alpha1.SchedulingSpec{
				NodeSelector: map[string]string{"pool": "cache"},
				Tolerations:  []corev1.Toleration{{Key: "cache", Operator: corev1.TolerationOpExists}},
			}
		})},
	}
	builder := newBuilder(t)
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			in := inputFor(t, tt.instance)
			in.ServiceMonitors = tt.serviceMonitors
			objects, err := builder.Build(t.Context(), in)
			require.NoError(t, err)
			assertGolden(t, filepath.Join("testdata", "golden", name+".yaml"), objects)
		})
	}
}

func assertGolden(t *testing.T, path string, objects []*unstructured.Unstructured) {
	t.Helper()
	var got bytes.Buffer
	for _, object := range objects {
		document, err := yaml.Marshal(object.Object)
		require.NoError(t, err)
		got.WriteString("---\n")
		got.Write(document)
	}
	if *update {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, got.Bytes(), 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), got.String(), "run with -update and review the difference")
}

// Turning TLS on or off must not restart Redis.
func TestBuilder_Build_TLSLeavesRedisPodsAlone(t *testing.T) {
	builder := newBuilder(t)
	podTemplate := func(changes ...func(*v1alpha1.RedisInstance)) any {
		objects, err := builder.Build(t.Context(), inputFor(t, redistest.NewInstance(changes...)))
		require.NoError(t, err)
		redis, err := find(objects, "StatefulSet")
		require.NoError(t, err)
		template, _, err := unstructured.NestedMap(redis.Object, "spec", "template")
		require.NoError(t, err)
		return template
	}
	assert.Equal(t, podTemplate(), podTemplate(redistest.WithTLS))
}

// The chart uses the instance's name as the key of a label, next to its own. A
// name that hides one of those must be refused when it is chosen.
func TestBuilder_Build_AcceptedNamesKeepSelectorsIntact(t *testing.T) {
	builder := newBuilder(t)
	for _, name := range []string{"app", "release", "chart", "heritage", "component", "exporter", "replica", "redis", "null", "true", "yes", "off"} {
		if naming.ValidateInstanceName(name) != nil {
			continue
		}
		objects, err := builder.Build(t.Context(), inputFor(t, redistest.NewInstance(func(i *v1alpha1.RedisInstance) { i.Name = name })))
		if !assert.NoError(t, err, name) {
			continue
		}
		for _, kind := range []string{"StatefulSet", "Deployment"} {
			workload, err := find(objects, kind)
			require.NoError(t, err)
			selector, _, err := unstructured.NestedStringMap(workload.Object, "spec", "selector", "matchLabels")
			require.NoError(t, err)
			labels, _, err := unstructured.NestedStringMap(workload.Object, "spec", "template", "metadata", "labels")
			require.NoError(t, err)
			assert.Subset(t, labels, selector, "%s of an instance named %q", kind, name)
		}
	}
}

func TestBuilder_Build_WaitsForTheCertificate(t *testing.T) {
	in := inputFor(t, redistest.NewInstance(redistest.WithTLS))
	in.Certificate = nil
	_, err := newBuilder(t).Build(t.Context(), in)
	assert.ErrorContains(t, err, "not been issued")
}

// Every object must survive a real API server's validation, which knows more than
// any schema does.
func TestBuilder_Build_IsAcceptedByTheAPIServer(t *testing.T) {
	kube := kubetest.Start(t, runtime.NewScheme(), "test/fixtures/crds")
	builder := newBuilder(t)
	namespace := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": "redis"},
	}}
	require.NoError(t, kube.Create(t.Context(), namespace))

	in := everything()
	redistest.WithNetworkPolicy(in.Instance)
	in.Instance.Labels[naming.LabelCostCenter] = "4411"
	in.Certificate = servingCertificate(t, "test certificate", "test key")
	in.KubeVersion, in.ServiceMonitors = "v1.37.0", false
	objects, err := builder.Build(t.Context(), in)
	require.NoError(t, err)
	for _, object := range objects {
		t.Run(object.GetKind()+" "+object.GetName(), func(t *testing.T) {
			options := []client.ApplyOption{client.FieldOwner("nanaki-controller"), client.ForceOwnership}
			require.NoError(t, kube.Apply(t.Context(), client.ApplyConfigurationFromUnstructured(object.DeepCopy()), options...))
			first := resourceVersion(t, kube, object)
			require.NoError(t, kube.Apply(t.Context(), client.ApplyConfigurationFromUnstructured(object.DeepCopy()), options...))
			assert.Equal(t, first, resourceVersion(t, kube, object), "applying again must change nothing")
		})
	}
}

// resourceVersion returns the version of the stored object.
func resourceVersion(t *testing.T, kube client.Client, object *unstructured.Unstructured) string {
	t.Helper()
	stored := &unstructured.Unstructured{}
	stored.SetGroupVersionKind(object.GroupVersionKind())
	require.NoError(t, kube.Get(t.Context(), client.ObjectKeyFromObject(object), stored))
	return stored.GetResourceVersion()
}

func TestBuilder_BuildCertificate(t *testing.T) {
	builder := newBuilder(t)
	instance := redistest.NewInstance(redistest.WithTLS)
	early, err := builder.BuildCertificate(instance, "cluster.local")
	require.NoError(t, err)
	assert.Equal(t, metav1.GetControllerOf(early).UID, instance.UID)

	objects, err := builder.Build(t.Context(), inputFor(t, instance))
	require.NoError(t, err)
	complete, err := find(objects, "Certificate")
	require.NoError(t, err)
	assert.Equal(t, complete, early, "applying one after the other must change nothing")

	_, err = builder.BuildCertificate(redistest.NewInstance(), "cluster.local")
	assert.ErrorContains(t, err, "does not use TLS")
}

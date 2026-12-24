package manifest

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

var update = flag.Bool("update", false, "rewrite the golden files")

const goldenDirectory = "../../test/fixtures/manifests"

// minimal returns the input for an instance of the engine with nothing optional, in an
// environment with default settings.
func minimal(engine instancespec.Engine) input {
	in := input{
		spec: instancespectest.RedisSpec(),
		env:  instancespec.DefaultEnvironmentSettings(),
		meta: RenderMeta{
			InstanceID: "0195f2c4-79ff-7d21-8a44-51b7e0c3d210", ChangeID: "0195f2c4-7a10-7c3e-9b1e-2f6d0c1a9e55",
			RequestedBy: "dev@example.com",
		},
	}
	if engine == instancespec.EngineDragonfly {
		in.spec = instancespectest.DragonflySpec()
		in.spec.Dragonfly.Snapshot = nil
	}
	in.spec.Config = nil
	in.version, _ = instancespectest.NewCatalog().Version(engine, in.spec.Version)
	return in
}

// full returns the input for an instance of the engine with everything optional.
func full(engine instancespec.Engine) input {
	in := minimal(engine)
	in.spec.TLS = true
	in.env.TLS = &instancespec.TLSSettings{
		IssuerKind: "ClusterIssuer", IssuerName: "internal-ca", IssuerGroup: "cert-manager.io",
		Duration: "8760h", RenewBefore: "720h", ClusterDomain: "cluster.local",
	}
	in.env.KeyVault = &instancespec.KeyVaultSettings{
		VaultURL: "https://kv-platform-prod.vault.azure.net", SecretNamePrefix: "nanaki-", DeletionPolicy: "Retain",
	}
	in.env.NetworkPolicy.MonitoringPodSelector = map[string]string{"app.kubernetes.io/name": "prometheus"}
	in.env.Scheduling = instancespec.SchedulingSettings{
		NodeSelector: map[string]string{"pool": "cache"},
		Tolerations:  []corev1.Toleration{{Key: "cache", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}},
	}
	in.env.Redis.CPULimitMillis = new(1500)
	if engine == instancespec.EngineRedis {
		in.spec.Config = map[string]string{"maxmemory-policy": "allkeys-lru", "notify-keyspace-events": `"Ex"`, "timeout": "300"}
		return in
	}
	in.spec.Config = map[string]string{"cache_mode": "true", "dbnum": "4"}
	in.spec.Dragonfly.Snapshot = instancespectest.DragonflySpec().Dragonfly.Snapshot
	in.spec.Dragonfly.Tiering = &instancespec.TieringOptions{StorageGb: 32, StorageClassName: "managed-csi-premium"}
	return in
}

func renderInput(in input) ([]byte, error) { return Render(in.spec, in.env, in.version, in.meta) }

func mustRender(t *testing.T, in input) []byte {
	t.Helper()
	data, err := renderInput(in)
	require.NoError(t, err)
	return data
}

func goldenInputs() map[string]input {
	return map[string]input{
		"redis-minimal":     minimal(instancespec.EngineRedis),
		"redis-full":        full(instancespec.EngineRedis),
		"dragonfly-minimal": minimal(instancespec.EngineDragonfly),
		"dragonfly-full":    full(instancespec.EngineDragonfly),
	}
}

// A difference here means that the next change of every instance also changes this.
func TestRender_MatchesGoldenFiles(t *testing.T) {
	for name, in := range goldenInputs() {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(goldenDirectory, name+".yaml")
			got := mustRender(t, in)
			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o600))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got), "run with -update and review the difference")
			assert.Equal(t, got, mustRender(t, in), "not the same twice")
		})
	}
}

func TestRender_FormatsTheFile(t *testing.T) {
	text := string(mustRender(t, full(instancespec.EngineDragonfly)))
	assert.True(t, strings.HasPrefix(text, "# Managed by Nanaki. Changes made by hand will be overwritten by the next Portal change.\n# Checksum: sha256:"))
	assert.True(t, strings.HasSuffix(text, "\n") && !strings.HasSuffix(text, "\n\n"))
	assert.NotContains(t, text, "\r")
	assert.NotContains(t, text, "null")
	assert.NotContains(t, text, "status:")

	var kinds []string
	for _, object := range objectsOf(t, []byte(text)) {
		kinds = append(kinds, object.GetKind())
		assert.Equal(t, "Delete=false", object.GetAnnotations()["argocd.argoproj.io/sync-options"],
			"deleting the Application in Argo CD must not delete the %s", object.GetKind())
	}
	assert.Equal(t, []string{"InstanceCredential", "Certificate", "NetworkPolicy", "Dragonfly"}, kinds)
}

func TestRender_WritesTheCanonicalSpec(t *testing.T) {
	in := minimal(instancespec.EngineRedis)
	in.spec.Config = map[string]string{"b": "<&>", "a": "1"}
	want, err := instancespec.CanonicalJSON(in.spec)
	require.NoError(t, err)
	primary := objectsOf(t, mustRender(t, in))[0]
	assert.Equal(t, string(want), primary.GetAnnotations()[naming.AnnotationSpec])
}

func TestRender_LeavesOutTheNetworkPolicyIfItIsOff(t *testing.T) {
	in := full(instancespec.EngineDragonfly)
	in.env.NetworkPolicy.Enabled = false
	assert.NotContains(t, string(mustRender(t, in)), "NetworkPolicy")
}

// The API server refuses what the CRDs do not allow, also fields they do not have. The
// CRDs of cert-manager and the Dragonfly operator are the projects' own.
func TestRender_IsAcceptedByTheAPIServer(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	kube := kubetest.Start(t, scheme, "api/crds", "test/fixtures/crds")
	for name, in := range goldenInputs() {
		t.Run(name, func(t *testing.T) {
			settings := &in.env.Redis.EngineSettings
			if in.spec.Engine == instancespec.EngineDragonfly {
				settings = &in.env.Dragonfly.EngineSettings
			}
			settings.Namespace = name
			require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}))
			for _, object := range objectsOf(t, mustRender(t, in)) {
				assert.Equal(t, name, object.GetNamespace())
				assert.NoError(t, kube.Create(t.Context(), object), object.GetKind())
			}
		})
	}
}

func TestRender_RefusesWhatDoesNotFitTogether(t *testing.T) {
	const redis, dragonfly = instancespec.EngineRedis, instancespec.EngineDragonfly
	tests := map[string]struct {
		in     input
		change func(*input)
		want   string
	}{
		"unknown engine":          {full(redis), func(in *input) { in.spec.Engine = "valkey" }, `unknown engine "valkey"`},
		"no Redis options":        {full(redis), func(in *input) { in.spec.Redis = nil }, "the options of redis"},
		"no Dragonfly options":    {full(dragonfly), func(in *input) { in.spec.Dragonfly = nil }, "the options of dragonfly"},
		"options of both":         {full(redis), func(in *input) { in.spec.Dragonfly = &instancespec.DragonflyOptions{} }, "no other engine"},
		"options of the other":    {full(dragonfly), func(in *input) { in.spec.Engine = redis }, "the options of redis"},
		"another version":         {full(redis), func(in *input) { in.version.Version = "8.8.6" }, `asks for version "8.12.2", not "8.8.6"`},
		"no image":                {full(redis), func(in *input) { in.version.Image = "" }, "has no image"},
		"no issuer":               {full(redis), func(in *input) { in.env.TLS = nil }, "no certificate issuer"},
		"Redis duration":          {full(redis), func(in *input) { in.env.TLS.Duration = "365d" }, "tls.duration"},
		"Dragonfly renewal":       {full(dragonfly), func(in *input) { in.env.TLS.RenewBefore = "" }, "tls.renewBefore"},
		"tells which instance is": {full(dragonfly), func(in *input) { in.version.Image = "" }, "render session-store: "},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			tt.change(&tt.in)
			_, err := renderInput(tt.in)
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

// The storage class of a volume cannot change, so that of the environment is only for
// new instances (D-37).
func TestRender_KeepsTheStorageClassOfTheInstance(t *testing.T) {
	for _, engine := range []instancespec.Engine{instancespec.EngineRedis, instancespec.EngineDragonfly} {
		in := full(engine)
		before := mustRender(t, in)
		in.env.Redis.StorageClassName, in.env.Dragonfly.StorageClassName, in.env.Dragonfly.TieringStorageClassName = "x", "y", "z"
		require.Equal(t, string(before), string(mustRender(t, in)), engine)
	}
}

func TestIsCanonical(t *testing.T) {
	for name, in := range goldenInputs() {
		t.Run(name, func(t *testing.T) {
			data := mustRender(t, in)
			isCanonical := func(data []byte, in input) bool {
				return IsCanonical(data, in.spec, in.env, in.version, in.meta)
			}
			assert.True(t, isCanonical(data, in))

			edited := bytes.Replace(data, []byte("replicas: "), []byte("replicas: 1"), 1)
			assert.False(t, isCanonical(edited, in), "an edited field")
			assert.False(t, isCanonical(append(data, '\n'), in), "one more character")
			assert.False(t, isCanonical(bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n")), in), "other line ends")

			other := in
			other.env.Redis.Namespace, other.env.Dragonfly.Namespace = "elsewhere", "elsewhere"
			assert.False(t, isCanonical(data, other), "other settings")
			broken := in
			broken.version.Image = ""
			assert.False(t, isCanonical(data, broken), "cannot be rendered")
			assert.False(t, isCanonical(nil, broken), "nor is it nothing")

			withoutChecksum := bytes.Join(slices.Delete(bytes.Split(data[:len(data):len(data)], []byte("\n")), 1, 2), []byte("\n"))
			assert.True(t, isCanonical(withoutChecksum, in), "without its checksum")
		})
	}
}

func TestIsUntouched(t *testing.T) {
	for name, in := range goldenInputs() {
		t.Run(name, func(t *testing.T) {
			data := mustRender(t, in)
			assert.True(t, IsUntouched(data))
			assert.False(t, IsUntouched(bytes.Replace(data, []byte("replicas: "), []byte("replicas: 1"), 1)), "an edited field")
			assert.False(t, IsUntouched(append(bytes.Clone(data), '\n')), "one more character")
			assert.False(t, IsUntouched(bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))), "other line ends")
			assert.False(t, IsUntouched(append([]byte("# mine\n"), data...)), "a comment above")
			assert.False(t, IsUntouched(bytes.Replace(data, []byte("sha256:"), []byte("sha256:0"), 1)), "another checksum")
		})
	}
	assert.False(t, IsUntouched(nil))
	assert.False(t, IsUntouched([]byte(header+"kind: Dragonfly\n")), "no checksum")
	assert.False(t, IsUntouched([]byte(header+checksumPrefix)), "nothing else")
}

// A new release may add a label, or the library may wrap lines in another way. That must
// not look as if somebody had edited every file there is.
func TestIsUntouched_KnowsTheFilesOfOtherReleases(t *testing.T) {
	in := minimal(instancespec.EngineRedis)
	_, objects, _ := bytes.Cut(mustRender(t, in)[len(header):], []byte("\n"))
	older := seal(bytes.Replace(objects, []byte("  labels:\n"), []byte("  labels:\n    old: label\n"), 1))
	assert.False(t, IsCanonical(older, in.spec, in.env, in.version, in.meta))
	assert.True(t, IsUntouched(older))
}

// objectsOf returns the objects in a file.
func objectsOf(t *testing.T, data []byte) []*unstructured.Unstructured {
	t.Helper()
	var objects []*unstructured.Unstructured
	for document := range strings.SplitSeq(string(data), "\n---\n") {
		object := &unstructured.Unstructured{}
		require.NoError(t, yaml.UnmarshalStrict([]byte(document), &object.Object))
		objects = append(objects, object)
	}
	return objects
}

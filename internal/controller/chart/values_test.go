package chart

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

// everything returns an input that makes BuildValues emit every value it can.
func everything() ValuesInput {
	instance := redistest.NewInstance(redistest.WithTLS, func(i *v1alpha1.RedisInstance) {
		i.Annotations = map[string]string{naming.AnnotationRestartRequestedAt: "2026-12-21T15:04:05Z"}
		i.Spec.Config = map[string]v1alpha1.ConfigValue{"maxmemory-policy": "allkeys-lfu"}
		i.Spec.Scheduling = &v1alpha1.SchedulingSpec{
			NodeSelector: map[string]string{"pool": "cache"},
			Tolerations:  []corev1.Toleration{{Key: "cache", Operator: corev1.TolerationOpExists}},
		}
		i.Spec.Proxy.Replicas = new(int32(2))
	})
	return ValuesInput{
		Instance: instance, Config: config.Default(), CredentialsSecret: naming.CredentialsSecret(instance.Name),
		FinalizedCredVersion: 3, AcceptedCredVersion: 4,
		EffectiveStorage: resource.MustParse("4Gi"), VolumeResizeNudge: "4Gi", ServiceMonitors: true,
	}
}

// Helm ignores values it does not know, so a misspelt path would go unnoticed.
func TestBuildValues_UsesOnlyPathsTheChartHas(t *testing.T) {
	chart, err := Load()
	require.NoError(t, err)
	built, err := BuildValues(everything())
	require.NoError(t, err)
	assertKnown(t, "", built, chart.chart.Values)
}

func assertKnown(t *testing.T, path string, built, defaults map[string]any) {
	t.Helper()
	for key, value := range built {
		standard, known := defaults[key]
		here := path + "." + key
		if !assert.True(t, known, "the chart has no value %s", here) {
			continue
		}
		child, isMap := value.(map[string]any)
		standardChild, standardIsMap := standard.(map[string]any)
		// Empty defaults are free-form, as are the settings of redis.conf and what the chart
		// copies into the Deployment.
		isFreeForm := len(standardChild) == 0 || here == ".redis.config" || here == ".haproxy.deploymentStrategy"
		if isMap && standardIsMap && !isFreeForm {
			assertKnown(t, here, child, standardChild)
		}
	}
}

func TestBuildValues_MapsTheInstance(t *testing.T) {
	built, err := BuildValues(everything())
	require.NoError(t, err)
	redis := built["redis"].(values)
	proxy := built["haproxy"].(values)

	assert.Equal(t, "orders-cache", built["fullnameOverride"])
	assert.Equal(t, values{"maxmemory": "768mb", "maxmemory-policy": "allkeys-lfu"}, redis["config"])
	assert.Equal(t, values{"type": "OnDelete"}, redis["updateStrategy"])
	assert.Equal(t, []any{}, redis["disableCommands"], "flushing must work")
	assert.Equal(t, values{
		naming.AnnotationCredentialsVersion: "3",
		naming.AnnotationRestartedAt:        "2026-12-21T15:04:05Z",
		naming.AnnotationVolumeResize:       "4Gi",
	}, redis["podAnnotations"])
	assert.Equal(t, int64(2), built["sentinel"].(values)["quorum"])
	assert.Equal(t, "4Gi", built["persistentVolume"].(values)["size"], "the effective size, not the requested one")
	assert.Equal(t, int64(2), proxy["replicas"])
	assert.Equal(t, values{"pool": "cache"}, built["nodeSelector"])
	assert.Equal(t, "orders-cache-proxy-tls", proxy["tls"].(values)["secretName"])
	assert.Equal(t, values{"create": false}, built["rbac"])
}

func TestBuildValues_LeavesOutWhatIsNotSet(t *testing.T) {
	in := everything()
	in.Instance = redistest.NewInstance()
	in.VolumeResizeNudge = ""
	built, err := BuildValues(in)
	require.NoError(t, err)
	assert.NotContains(t, built, "nodeSelector")
	assert.NotContains(t, built["haproxy"], "tls")
	assert.Equal(t, int64(3), built["haproxy"].(values)["replicas"])
	assert.Equal(t, values{naming.AnnotationCredentialsVersion: "3"}, built["redis"].(values)["podAnnotations"])
}

// With one pod per node, a pod too many may never find a node.
func TestBuildValues_ReplacesProxiesInPlaceIfEachNeedsANode(t *testing.T) {
	in := everything()
	in.Config.Proxy.HardAntiAffinity = true
	built, err := BuildValues(in)
	require.NoError(t, err)
	assert.Equal(t, values{"type": "RollingUpdate", "rollingUpdate": values{"maxSurge": int64(0), "maxUnavailable": int64(1)}},
		built["haproxy"].(values)["deploymentStrategy"])
	in.Config.Proxy.HardAntiAffinity = false
	built, err = BuildValues(in)
	require.NoError(t, err)
	assert.NotContains(t, built["haproxy"], "deploymentStrategy")
}

// maxmemory 0 would mean no limit at all.
func TestBuildValues_RefusesTinyMemory(t *testing.T) {
	in := everything()
	in.Instance.Spec.Resources.Limits = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("512Ki")}
	_, err := BuildValues(in)
	assert.ErrorContains(t, err, "too small")
}

func TestSplitImage(t *testing.T) {
	repository, tag, err := splitImage("localhost:5000/library/redis:8.12.2")
	require.NoError(t, err)
	assert.Equal(t, "localhost:5000/library/redis", repository)
	assert.Equal(t, "8.12.2", tag)
	for _, image := range []string{"", "redis", "redis:", ":8", "localhost:5000/redis"} {
		_, _, err := splitImage(image)
		assert.Error(t, err, image)
	}
}

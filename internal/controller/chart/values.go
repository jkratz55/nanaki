package chart

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	defaultProxyReplicas = 3
	bytesPerMiB          = 1 << 20
	// proxyCertificateDir is not the chart's default, /tmp, because the volume
	// would hide the container's temporary directory.
	proxyCertificateDir = "/etc/nanaki/tls/"
	proxyCertificateKey = "tls.pem"

	// proxyDrainSeconds is how long a proxy that is going away goes on accepting
	// connections. The nodes need a moment to stop sending it any.
	proxyDrainSeconds = 5
)

// values are Helm values.
type values = map[string]any

// ValuesInput is everything that determines an instance's objects. The
// reconciler assembles it from the RedisInstance, the configuration and the
// observed state of the cluster.
type ValuesInput struct {
	Instance *v1alpha1.RedisInstance
	Config   config.ControllerConfig

	CredentialsSecret string // name of the Secret with the key "password"
	// FinalizedCredVersion is stamped on Redis pods and AcceptedCredVersion on
	// HAProxy pods, so that each restarts at the right moment of a password
	// rotation (SPEC §8.9.2).
	FinalizedCredVersion int64
	AcceptedCredVersion  int64

	// Certificate is what cert-manager issued. Required if the instance uses TLS.
	Certificate *ServingCertificate

	EffectiveStorage  resource.Quantity // may lag behind spec.persistence.size (SPEC §8.8)
	VolumeResizeNudge string            // the new size if pods must restart to finish a resize

	KubeVersion     string // of the cluster, such as "v1.37.0"
	ServiceMonitors bool   // create ServiceMonitors
}

// tls reports whether clients connect with TLS.
func (in ValuesInput) tls() bool { return in.Instance.Spec.TLS != nil }

// BuildValues maps an instance to values of the chart, following the table of
// SPEC §8.5. What the table does not mention keeps the chart's default.
func BuildValues(in ValuesInput) (map[string]any, error) {
	spec := in.Instance.Spec
	repository, tag, err := splitImage(spec.Image)
	if err != nil {
		return nil, err
	}
	redis, err := redisValues(in)
	if err != nil {
		return nil, err
	}
	proxy, err := proxyValues(in)
	if err != nil {
		return nil, err
	}
	result := values{
		"fullnameOverride":    in.Instance.Name,
		"image":               values{"repository": repository, "tag": tag},
		"replicas":            int64(spec.Replicas),
		"auth":                true,
		"existingSecret":      in.CredentialsSecret,
		"authKey":             v1alpha1.SecretKeyPassword,
		"redis":               redis,
		"haproxy":             proxy,
		"podDisruptionBudget": values{"maxUnavailable": int64(1)},
		"hardAntiAffinity":    in.Config.Redis.HardAntiAffinity,
		"persistentVolume": values{
			"enabled":      true,
			"storageClass": spec.Persistence.StorageClassName,
			"size":         in.EffectiveStorage.String(),
		},
		// The chart's scripts do not use the Kubernetes API.
		"rbac":           values{"create": false},
		"serviceAccount": values{"create": true, "automountToken": false},
		// Nanaki writes its own policies.
		"networkPolicy":  values{"enabled": false},
		"prometheusRule": values{"enabled": false},
	}
	if err := addSidecars(result, in); err != nil {
		return nil, err
	}
	return result, addScheduling(result, spec.Scheduling)
}

// configArgument returns the value as redis.conf wants it. Redis refuses to start if
// there is nothing after the name of a setting, and wants a pair of quotes instead.
// Others are left alone, because a value may consist of several arguments.
func configArgument(value string) string {
	if strings.TrimSpace(value) == "" {
		return `""`
	}
	return value
}

func redisValues(in ValuesInput) (values, error) {
	spec := in.Instance.Spec
	maxMemoryMb := instancespec.RedisMaxMemoryMb(int(spec.Resources.Limits.Memory().Value()/bytesPerMiB), int(spec.MaxMemoryPercent))
	if maxMemoryMb <= 0 {
		// Redis takes 0 to mean "no limit".
		return nil, errors.New("the memory limit is too small to derive maxmemory from")
	}
	settings := values{"maxmemory": strconv.Itoa(maxMemoryMb) + "mb"}
	for key, value := range spec.Config {
		settings[key] = configArgument(string(value))
	}
	annotations := values{naming.AnnotationCredentialsVersion: strconv.FormatInt(in.FinalizedCredVersion, 10)}
	if restartedAt := in.Instance.Annotations[naming.AnnotationRestartRequestedAt]; restartedAt != "" {
		annotations[naming.AnnotationRestartedAt] = restartedAt
	}
	if in.VolumeResizeNudge != "" {
		annotations[naming.AnnotationVolumeResize] = in.VolumeResizeNudge
	}
	resources, err := toValues(&spec.Resources)
	if err != nil {
		return nil, err
	}
	return values{
		"startupProbe":                  values{"override": redisStartupProbe()},
		"port":                          int64(naming.PortPrimary),
		"masterGroupName":               naming.SentinelMasterGroup,
		"config":                        settings,
		"disableCommands":               []any{}, // the default would break the flush operation
		"resources":                     resources,
		"terminationGracePeriodSeconds": in.Config.Redis.TerminationGracePeriodSeconds,
		"updateStrategy":                values{"type": "OnDelete"}, // Nanaki replaces pods itself
		"podAnnotations":                annotations,
	}, nil
}

// redisStartupProbe returns a probe that is content once Redis answers, even if only that it is
// loading its data. The chart waits until Redis is ready instead, and ends the container after
// 90 seconds. That is too short to load some gigabytes, or to copy them from the master, and
// so a large instance could never start again. Whether a pod is ready is for the readiness probe.
func redisStartupProbe() values {
	return values{
		"exec":                values{"command": []any{"sh", "-c", "/health/redis_liveness.sh"}},
		"initialDelaySeconds": int64(5),
		"periodSeconds":       int64(5),
		"timeoutSeconds":      int64(15),
		"failureThreshold":    int64(24),
	}
}

func proxyValues(in ValuesInput) (values, error) {
	replicas := int64(defaultProxyReplicas)
	if configured := in.Instance.Spec.Proxy.Replicas; configured != nil {
		replicas = int64(*configured)
	}
	sizing := &in.Config.Proxy.Resources
	if own := in.Instance.Spec.Proxy.Resources; own != nil {
		sizing = own
	}
	resources, err := toValues(sizing)
	if err != nil {
		return nil, err
	}
	result := values{
		"enabled":             true,
		"replicas":            replicas,
		"servicePort":         int64(naming.PortPrimary),
		"containerPort":       int64(naming.PortPrimary),
		"readOnly":            values{"enabled": true, "port": int64(naming.PortReadOnly)},
		"service":             values{"type": string(corev1.ServiceTypeClusterIP)},
		"resources":           resources,
		"hardAntiAffinity":    in.Config.Proxy.HardAntiAffinity,
		"podDisruptionBudget": values{"maxUnavailable": int64(1)},
		"lifecycle":           values{"preStop": values{"sleep": values{"seconds": int64(proxyDrainSeconds)}}},
		"metrics": values{
			"enabled":        in.Config.Proxy.MetricsEnabled,
			"serviceMonitor": values{"enabled": in.ServiceMonitors},
		},
		"serviceAccount": values{"create": true, "automountToken": false},
		"networkPolicy":  values{"enabled": false},
	}
	if in.Config.Proxy.HardAntiAffinity {
		// If every node has a pod, there is no room for a new one until an old one has gone.
		result["deploymentStrategy"] = values{
			"type": string(appsv1.RollingUpdateDeploymentStrategyType), "rollingUpdate": values{"maxSurge": int64(0), "maxUnavailable": int64(1)},
		}
	}
	if in.tls() {
		result["tls"] = values{
			"enabled":       true,
			"secretName":    naming.RedisProxyCertificateSecret(in.Instance.Name),
			"keyName":       proxyCertificateKey,
			"certMountPath": proxyCertificateDir,
		}
	}
	return result, nil
}

// addSidecars configures the containers that run beside Redis.
func addSidecars(result values, in ValuesInput) error {
	redis := in.Config.Redis
	for name, resources := range map[string]*corev1.ResourceRequirements{
		"sentinel":            &redis.Sentinel.Resources,
		"splitBrainDetection": &redis.SplitBrainDetection.Resources,
		"init":                &redis.Init.Resources,
		"exporter":            &redis.Exporter.Resources,
	} {
		converted, err := toValues(resources)
		if err != nil {
			return err
		}
		result[name] = values{"resources": converted}
	}
	result["sentinel"].(values)["quorum"] = int64(instancespec.SentinelQuorum(int(in.Instance.Spec.Replicas)))
	exporter := result["exporter"].(values)
	exporter["enabled"] = redis.Exporter.Enabled
	exporter["serviceMonitor"] = values{"enabled": in.ServiceMonitors}
	return nil
}

// addScheduling applies to Redis and HAProxy pods; the chart uses the general
// values for HAProxy as well.
func addScheduling(result values, scheduling *v1alpha1.SchedulingSpec) error {
	if scheduling == nil {
		return nil
	}
	converted, err := toValues(scheduling)
	if err != nil {
		return err
	}
	for _, key := range []string{"nodeSelector", "tolerations"} {
		if value, ok := converted[key]; ok {
			result[key] = value
		}
	}
	return nil
}

// splitImage splits "repository:tag" at the last colon, since the registry may
// have a port.
func splitImage(image string) (repository, tag string, err error) {
	colon := strings.LastIndex(image, ":")
	if colon <= 0 || colon == len(image)-1 || strings.Contains(image[colon:], "/") {
		return "", "", fmt.Errorf("image %q is not of the form repository:tag", image)
	}
	return image[:colon], image[colon+1:], nil
}

// toValues converts a Kubernetes type, given as a pointer, to plain values.
func toValues(object any) (values, error) {
	converted, err := runtime.DefaultUnstructuredConverter.ToUnstructured(object)
	if err != nil {
		return nil, fmt.Errorf("convert %T: %w", object, err)
	}
	return converted, nil
}

package manifest

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/instancespec"
)

// redisObjects returns the RedisInstance, from which the Controller makes everything else.
func redisObjects(in input) ([]any, error) {
	object, err := in.primaryMeta()
	if err != nil {
		return nil, err
	}
	tls, err := redisTLS(in)
	if err != nil {
		return nil, err
	}
	settings := in.env.Redis
	return []any{&v1alpha1.RedisInstance{
		TypeMeta:   metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: v1alpha1.KindRedisInstance},
		ObjectMeta: object,
		Spec: v1alpha1.RedisInstanceSpec{
			Image:            in.version.Image,
			Version:          in.version.Version,
			Replicas:         int32(in.spec.Replicas), //nolint:gosec // Validated: at most 7.
			Resources:        redisResources(in.spec.MemoryMb, settings),
			MaxMemoryPercent: int32(settings.MaxMemoryPercent), //nolint:gosec // Validated: a percentage.
			Config:           redisConfig(in.spec.Config),
			Persistence: v1alpha1.PersistenceSpec{
				Size: gibibytes(in.spec.Redis.StorageGb), StorageClassName: in.spec.Redis.StorageClassName,
			},
			TLS:           tls,
			Proxy:         v1alpha1.ProxySpec{Replicas: new(int32(settings.ProxyReplicas))}, //nolint:gosec // A handful.
			Credentials:   v1alpha1.CredentialsSpec{KeyVault: keyVault(in.env.KeyVault, in.spec.Name)},
			NetworkPolicy: redisNetworkPolicy(in.env.NetworkPolicy),
			Scheduling:    redisScheduling(in.env.Scheduling),
		},
	}}, nil
}

func redisResources(memoryMb int, settings instancespec.RedisSettings) corev1.ResourceRequirements {
	resources := corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceMemory: mebibytes(memoryMb),
			corev1.ResourceCPU:    *resource.NewMilliQuantity(int64(settings.CPURequestMillis), resource.DecimalSI),
		},
		Limits: corev1.ResourceList{corev1.ResourceMemory: mebibytes(memoryMb)},
	}
	if settings.CPULimitMillis != nil {
		resources.Limits[corev1.ResourceCPU] = *resource.NewMilliQuantity(int64(*settings.CPULimitMillis), resource.DecimalSI)
	}
	return resources
}

func redisConfig(config map[string]string) map[string]v1alpha1.ConfigValue {
	values := make(map[string]v1alpha1.ConfigValue, len(config))
	for key, value := range config {
		values[key] = v1alpha1.ConfigValue(value)
	}
	return values
}

// redisTLS returns nil if the instance has no TLS.
func redisTLS(in input) (*v1alpha1.TLSSpec, error) {
	if !in.spec.TLS {
		return nil, nil
	}
	settings := *in.env.TLS
	duration, renewBefore, err := certificateLifetime(settings)
	if err != nil {
		return nil, err
	}
	return &v1alpha1.TLSSpec{
		IssuerRef: v1alpha1.IssuerReference{Group: settings.IssuerGroup, Kind: settings.IssuerKind, Name: settings.IssuerName},
		Duration:  duration, RenewBefore: renewBefore,
	}, nil
}

func redisNetworkPolicy(settings instancespec.NetworkPolicySettings) *v1alpha1.NetworkPolicySpec {
	if !settings.Enabled {
		return &v1alpha1.NetworkPolicySpec{}
	}
	return &v1alpha1.NetworkPolicySpec{
		Enabled:               true,
		MonitoringNamespaces:  settings.MonitoringNamespaces,
		MonitoringPodSelector: settings.MonitoringPodSelector,
	}
}

// redisScheduling returns nil if the pods may run on any node.
func redisScheduling(settings instancespec.SchedulingSettings) *v1alpha1.SchedulingSpec {
	if len(settings.NodeSelector) == 0 && len(settings.Tolerations) == 0 {
		return nil
	}
	return &v1alpha1.SchedulingSpec{NodeSelector: settings.NodeSelector, Tolerations: settings.Tolerations}
}

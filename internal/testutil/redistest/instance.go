package redistest

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/naming"
)

// NewInstance returns a small, valid instance named orders-cache with the
// defaults the API server would fill in, after applying changes to it.
func NewInstance(changes ...func(*v1alpha1.RedisInstance)) *v1alpha1.RedisInstance {
	memory := corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("1024Mi")}
	instance := &v1alpha1.RedisInstance{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "orders-cache",
			Namespace: "redis",
			UID:       "0195f2c4-79ff-7d21-8a44-51b7e0c3d210",
			Labels: map[string]string{
				naming.LabelTeam:       "payments",
				naming.LabelCostCenter: "CC-4411",
			},
		},
		Spec: v1alpha1.RedisInstanceSpec{
			Image:            "public.ecr.aws/docker/library/redis:8.12.2-alpine",
			Version:          "8.12.2",
			Replicas:         3,
			Resources:        corev1.ResourceRequirements{Requests: memory, Limits: memory},
			MaxMemoryPercent: 75,
			Persistence:      v1alpha1.PersistenceSpec{Size: resource.MustParse("2Gi"), StorageClassName: "managed-csi"},
		},
	}
	for _, change := range changes {
		change(instance)
	}
	return instance
}

// WithTLS gives an instance a certificate from the issuer "internal-ca".
func WithTLS(instance *v1alpha1.RedisInstance) {
	instance.Spec.TLS = &v1alpha1.TLSSpec{IssuerRef: v1alpha1.IssuerReference{
		Group: "cert-manager.io", Kind: "ClusterIssuer", Name: "internal-ca",
	}}
}

// WithNetworkPolicy restricts access to an instance, with Prometheus running in
// the namespace "monitoring".
func WithNetworkPolicy(instance *v1alpha1.RedisInstance) {
	instance.Spec.NetworkPolicy = &v1alpha1.NetworkPolicySpec{
		Enabled:              true,
		MonitoringNamespaces: []string{"monitoring"},
		AdminNamespaces:      []string{"nanaki-tools"},
	}
}

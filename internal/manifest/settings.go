package manifest

import (
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/instancespec"
)

// certificateLifetime reads the durations of the certificates of an environment.
func certificateLifetime(settings instancespec.TLSSettings) (duration, renewBefore *metav1.Duration, err error) {
	lifetime, err := time.ParseDuration(settings.Duration)
	if err != nil {
		return nil, nil, fmt.Errorf("the environment's tls.duration: %w", err)
	}
	margin, err := time.ParseDuration(settings.RenewBefore)
	if err != nil {
		return nil, nil, fmt.Errorf("the environment's tls.renewBefore: %w", err)
	}
	return &metav1.Duration{Duration: lifetime}, &metav1.Duration{Duration: margin}, nil
}

// keyVault says where the password of an instance is published, or nil if it is not.
func keyVault(settings *instancespec.KeyVaultSettings, instance string) *v1alpha1.KeyVaultSpec {
	if settings == nil {
		return nil
	}
	return &v1alpha1.KeyVaultSpec{
		VaultURL:       settings.VaultURL,
		SecretName:     settings.SecretNamePrefix + instance,
		DeletionPolicy: v1alpha1.DeletionPolicy(settings.DeletionPolicy),
	}
}

func mebibytes(n int) resource.Quantity {
	return *resource.NewQuantity(int64(n)<<20, resource.BinarySI)
}

func gibibytes(n int) resource.Quantity {
	return *resource.NewQuantity(int64(n)<<30, resource.BinarySI)
}

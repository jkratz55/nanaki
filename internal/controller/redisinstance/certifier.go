package redisinstance

import (
	"context"
	"errors"
	"fmt"
	"slices"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/apply"
	"github.com/jkratz55/nanaki/internal/controller/chart"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	reasonWaitingForCertificate = "WaitingForCertificate"
	certManagerMissing          = "TLS needs cert-manager, which is not installed in this cluster"
)

// certifier obtains the server certificate of an instance from cert-manager, and
// removes what is left of it afterwards (SPEC §8.10).
type certifier struct {
	client         client.Client
	lookup         lookup
	builder        *chart.Builder
	applier        *apply.Applier
	clusterDomain  string
	hasCertManager bool
}

// ensure returns the certificate HAProxy should serve, or nil if the instance
// does not use TLS. It halts until there is one, since serving plain text instead
// would be worse than not serving at all. The remark says why the Certificate could not be
// updated if there is one to go on with: cert-manager's webhook may be down, which must not
// keep an instance from being upgraded, restarted or scaled.
func (c *certifier) ensure(ctx context.Context, instance *v1alpha1.RedisInstance) (serving *chart.ServingCertificate, remark string, err error) {
	if instance.Spec.TLS == nil {
		return nil, "", nil
	}
	if !c.hasCertManager {
		return nil, "", &halt{reason: reasonWaitingForCertificate, needsHuman: true, message: certManagerMissing}
	}
	desired, err := c.builder.BuildCertificate(instance, c.clusterDomain)
	if err != nil {
		return nil, "", err
	}
	if err := c.applier.Apply(ctx, []*unstructured.Unstructured{desired}); err != nil {
		err = refuseInUse(instance, err)
		if _, isHalt := errors.AsType[*halt](err); isHalt || !isServingTLS(instance) {
			return nil, "", err
		}
		remark = "the Certificate could not be updated: " + err.Error()
	}
	certificate, err := c.lookup.certificate(ctx, instance)
	if err != nil {
		return nil, "", err
	}
	// A certificate that cannot be renewed must not keep a running instance from
	// being upgraded. The condition CertificateReady reports the problem.
	if isReady, message := certificateState(certificate); !isReady && !isServingTLS(instance) {
		return nil, "", &halt{reason: reasonWaitingForCertificate, message: message}
	}
	issued := &corev1.Secret{}
	key := client.ObjectKey{Namespace: instance.Namespace, Name: naming.CertificateSecret(instance.Name)}
	if err := c.client.Get(ctx, key, issued); client.IgnoreNotFound(err) != nil {
		return nil, "", fmt.Errorf("read the certificate's Secret: %w", err)
	}
	serving, err = chart.NewServingCertificate(issued)
	if err != nil {
		return nil, "", &halt{reason: reasonWaitingForCertificate, message: fmt.Sprintf("Secret %s: %s", key.Name, err)}
	}
	return serving, remark, nil
}

// certificateState reports whether a certificate, which may be nil, is valid, and
// what there is to say about it.
func certificateState(certificate *foreignapi.Certificate) (isReady bool, message string) {
	if certificate == nil {
		return false, "the certificate has not been requested yet"
	}
	isReady, message = certificate.IsReady()
	if failure := certificate.Failure(); failure != "" {
		return isReady, failure
	}
	if isReady {
		return true, ""
	}
	return false, message
}

// isServingTLS reports whether HAProxy has been given a certificate before.
func isServingTLS(instance *v1alpha1.RedisInstance) bool {
	return slices.Contains(instance.Status.Inventory, v1alpha1.InventoryEntry{
		Kind: "Secret", Name: naming.RedisProxyCertificateSecret(instance.Name),
	})
}

// remove deletes the certificate and both Secrets with its key. The inventory
// cannot be relied on for that: it does not list what was created while the
// instance was still waiting. The Certificate goes first, because cert-manager
// would create its Secret again.
func (c *certifier) remove(ctx context.Context, instance *v1alpha1.RedisInstance) error {
	var generated []apply.Reference
	if c.hasCertManager {
		generated = append(generated, apply.Reference{
			Group: foreignapi.CertificateGVK.Group, Kind: foreignapi.CertificateGVK.Kind, Name: naming.Certificate(instance.Name),
		})
	}
	generated = append(generated, apply.Reference{Kind: "Secret", Name: naming.RedisProxyCertificateSecret(instance.Name)})
	if err := c.applier.Prune(ctx, instance.Namespace, instance.UID, generated); err != nil {
		return err
	}
	issued := &corev1.Secret{}
	key := client.ObjectKey{Namespace: instance.Namespace, Name: naming.CertificateSecret(instance.Name)}
	if err := c.client.Get(ctx, key, issued); err != nil {
		return client.IgnoreNotFound(err)
	}
	if issued.Labels[naming.LabelInstance] != instance.Name {
		return nil
	}
	if err := c.client.Delete(ctx, issued); client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("delete the certificate's Secret: %w", err)
	}
	return nil
}

package credential

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/keyvault"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

const (
	finalizer = naming.FinalizerInstanceCredential
	// cleanUpTimeout is how long an unreachable vault can hold up a deletion.
	cleanUpTimeout = 10 * time.Minute
)

// Reasons of the condition KeyVaultSynced, besides those of package keyvault.
const (
	reasonDisabled   = "Disabled"
	reasonPending    = "Pending"
	reasonSynced     = "Synced"
	reasonSyncFailed = "KeyVaultSyncFailed" // of an event
	reasonSkipped    = "KeyVaultCleanupSkipped"
)

// SecretStore is what the reconciler needs of Azure Key Vault. Errors should be
// *keyvault.Failure.
type SecretStore interface {
	// Set adds a version to a secret and returns its identifier.
	Set(ctx context.Context, location keyvault.Location, content keyvault.Secret) (version string, err error)
	// Delete deletes a secret if there is one and it belongs to owner.
	Delete(ctx context.Context, location keyvault.Location, owner keyvault.Owner) error
}

// publisher keeps a copy of the current password in Azure Key Vault (SPEC §8.9.4).
// Nothing that goes wrong there affects the instance.
type publisher struct {
	store         SecretStore
	isEnabled     bool
	clusterName   string // in the Portal
	clusterDomain string
	retries       *retries
	clock         clock.Clock
	recorder      events.EventRecorder
	logger        *zap.Logger
}

// needsFinalizer reports whether the credential must not vanish before its secret
// has been deleted from the vault.
func (p *publisher) needsFinalizer(credential *v1alpha1.InstanceCredential) bool {
	desired := credential.Spec.KeyVault
	return p.isEnabled && desired != nil && desired.DeletionPolicy == v1alpha1.DeletionPolicyDelete
}

// publish brings the vault up to date and records that in the status. It returns
// when to try again, or 0 if there is no need to. Every write adds a version to the
// secret in the vault, so it writes only what is not there yet.
func (p *publisher) publish(ctx context.Context, credential *v1alpha1.InstanceCredential, password secret.Value) time.Duration {
	status := &credential.Status
	published, desired := status.KeyVault, credential.Spec.KeyVault
	if !p.isEnabled || isPublished(credential) {
		return 0
	}
	if desired == nil {
		if published != nil && controllerutil.ContainsFinalizer(credential, finalizer) { // The policy was Delete.
			p.abandon(ctx, credential, locationOf(published))
		}
		status.KeyVault = nil
		return 0
	}
	if status.AcceptedVersion != status.PasswordVersion {
		return 0 // The instance would refuse the password. The rotation comes back here.
	}
	if wait := p.retries.wait(credential); wait > 0 {
		return wait
	}

	target := keyvault.Location{VaultURL: desired.VaultURL, SecretName: desired.SecretName}
	version, err := p.store.Set(ctx, target, p.content(credential, password))
	if err != nil {
		return p.recordFailure(ctx, credential, err)
	}
	p.retries.forget(nameOf(credential))
	if published != nil && !locationOf(published).IsSame(target) && desired.DeletionPolicy == v1alpha1.DeletionPolicyDelete {
		p.abandon(ctx, credential, locationOf(published))
	}
	status.KeyVault = &v1alpha1.KeyVaultStatus{
		VaultURL: desired.VaultURL, SecretName: desired.SecretName,
		SyncedPasswordVersion: status.PasswordVersion, SecretVersion: version, SyncedAt: metav1.NewTime(p.clock.Now()),
	}
	logging.FromContext(ctx, p.logger).Info("published the password to Key Vault",
		zap.Stringer("secret", target), zap.Int64("version", status.PasswordVersion))
	return 0
}

// recordFailure explains in the status why the password is not in the vault.
func (p *publisher) recordFailure(ctx context.Context, credential *v1alpha1.InstanceCredential, err error) time.Duration {
	reason := keyvault.ReasonRequestFailed
	if failure, ok := errors.AsType[*keyvault.Failure](err); ok {
		reason = failure.Reason
	}
	setCondition(credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, reason, err.Error())
	wait, isFirst := p.retries.failed(credential)
	logger := logging.FromContext(ctx, p.logger).With(zap.String("reason", reason), zap.Duration("retry_after_seconds", wait), zap.Error(err))
	if reason == keyvault.ReasonRestoring {
		logger.Info("waiting for Key Vault to restore a deleted secret")
		return wait
	}
	logger.Warn("could not update Key Vault")
	if isFirst {
		p.warn(credential, reasonSyncFailed, err.Error())
	}
	return wait
}

// abandon deletes a secret that is no longer used. It tries only once: the status
// has room for one location, and that is needed for the new one.
func (p *publisher) abandon(ctx context.Context, credential *v1alpha1.InstanceCredential, location keyvault.Location) {
	err := p.store.Delete(ctx, location, p.ownerOf(credential))
	if err != nil {
		logging.FromContext(ctx, p.logger).Warn("left a secret in Key Vault", zap.Stringer("secret", location), zap.Error(err))
		p.warn(credential, reasonSkipped, "delete "+location.String()+" by hand: "+err.Error())
		return
	}
	logging.FromContext(ctx, p.logger).Info("deleted a secret from Key Vault", zap.Stringer("secret", location))
}

// retract deletes the secret of a credential that is being deleted. It returns 0 when
// the credential may go, which a vault cannot prevent for ever.
func (p *publisher) retract(ctx context.Context, credential *v1alpha1.InstanceCredential) time.Duration {
	locations := toRetract(credential)
	if len(locations) == 0 {
		return 0
	}
	if !p.isEnabled {
		p.warn(credential, reasonSkipped, "publishing to Key Vault is disabled; delete "+locations[0].String()+" by hand")
		return 0
	}
	remaining := credential.DeletionTimestamp.Add(cleanUpTimeout).Sub(p.clock.Now())
	if wait := min(p.retries.wait(credential), remaining); wait > 0 {
		return wait
	}
	for _, location := range locations {
		err := p.store.Delete(ctx, location, p.ownerOf(credential))
		if err == nil {
			logging.FromContext(ctx, p.logger).Info("deleted a secret from Key Vault", zap.Stringer("secret", location))
			continue
		}
		if remaining <= 0 {
			p.warn(credential, reasonSkipped, "delete "+location.String()+" by hand: "+err.Error())
			return 0
		}
		return min(p.recordFailure(ctx, credential, err), remaining)
	}
	return 0
}

// toRetract lists where the password of a credential may be. The wanted location
// counts even if the status does not mention it, since the Controller may have been
// stopped after writing to it.
func toRetract(credential *v1alpha1.InstanceCredential) []keyvault.Location {
	var result []keyvault.Location
	published, desired := credential.Status.KeyVault, credential.Spec.KeyVault
	if desired != nil {
		if desired.DeletionPolicy != v1alpha1.DeletionPolicyDelete {
			return nil
		}
		result = append(result, keyvault.Location{VaultURL: desired.VaultURL, SecretName: desired.SecretName})
	}
	if published != nil && (len(result) == 0 || !locationOf(published).IsSame(result[0])) {
		result = append(result, locationOf(published))
	}
	return result
}

// updateCondition derives the condition KeyVaultSynced. The explanation of a failure
// stays until the next attempt.
func (p *publisher) updateCondition(credential *v1alpha1.InstanceCredential) {
	conditions := &credential.Status.Conditions
	known := meta.FindStatusCondition(*conditions, v1alpha1.ConditionKeyVaultSynced)
	switch {
	case credential.Spec.KeyVault == nil:
		meta.RemoveStatusCondition(conditions, v1alpha1.ConditionKeyVaultSynced)
	case !p.isEnabled:
		setCondition(credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, reasonDisabled,
			"the Controller is configured not to publish passwords to Key Vault")
	case isPublished(credential):
		setCondition(credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionTrue, reasonSynced, "")
	case known == nil || known.Status == metav1.ConditionTrue || known.Reason == reasonDisabled:
		setCondition(credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, reasonPending,
			"the vault does not hold the current password yet")
	}
}

func (p *publisher) content(credential *v1alpha1.InstanceCredential, password secret.Value) keyvault.Secret {
	service := credential.Spec.InstanceName
	if credential.Spec.Engine == string(instancespec.EngineRedis) {
		service = naming.RedisProxy(service)
	}
	return keyvault.Secret{
		Owner: p.ownerOf(credential), Password: password, Version: credential.Status.PasswordVersion,
		Host: naming.ServiceHost(service, credential.Namespace, p.clusterDomain), Port: naming.PortPrimary,
	}
}

func (p *publisher) warn(credential *v1alpha1.InstanceCredential, reason, message string) {
	p.recorder.Eventf(credential, nil, corev1.EventTypeWarning, reason, "Publish", "%s", message)
}

// isPublished reports whether the vault is known to be as it should be.
func isPublished(credential *v1alpha1.InstanceCredential) bool {
	published, desired := credential.Status.KeyVault, credential.Spec.KeyVault
	if published == nil || desired == nil {
		return published == nil && desired == nil
	}
	return published.SyncedPasswordVersion == credential.Status.PasswordVersion &&
		locationOf(published).IsSame(keyvault.Location{VaultURL: desired.VaultURL, SecretName: desired.SecretName})
}

func locationOf(published *v1alpha1.KeyVaultStatus) keyvault.Location {
	return keyvault.Location{VaultURL: published.VaultURL, SecretName: published.SecretName}
}

func (p *publisher) ownerOf(credential *v1alpha1.InstanceCredential) keyvault.Owner {
	return keyvault.Owner{
		Cluster: p.clusterName, Namespace: credential.Namespace, Engine: credential.Spec.Engine, Instance: credential.Spec.InstanceName,
	}
}

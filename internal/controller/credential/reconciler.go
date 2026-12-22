package credential

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	maxConcurrentReconciles = 2
	resyncInterval          = 10 * time.Minute
	conflictRetryInterval   = time.Second
)

// Reconciler gives every InstanceCredential a Secret with a password.
type Reconciler struct {
	client   client.Client
	live     client.Reader
	recorder events.EventRecorder
	logger   *zap.Logger
}

// NewReconciler returns a Reconciler. live must read from the API server and not
// from a cache: whether a password exists is too important to ask a cache that
// may be behind.
func NewReconciler(kube client.Client, live client.Reader, recorder events.EventRecorder, logger *zap.Logger) *Reconciler {
	return &Reconciler{client: kube, live: live, recorder: recorder, logger: logger.Named("controller.credential")}
}

// SetupWithManager registers the reconciler and what it watches.
func (r *Reconciler) SetupWithManager(manager ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(manager).
		For(&v1alpha1.InstanceCredential{}, builder.WithPredicates(
			predicate.Or(predicate.GenerationChangedPredicate{}, predicate.AnnotationChangedPredicate{}))).
		Owns(&corev1.Secret{}).
		WithOptions(controller.Options{MaxConcurrentReconciles: maxConcurrentReconciles}).
		Complete(r)
}

// Reconcile implements reconcile.Reconciler (SPEC §8.9.1).
func (r *Reconciler) Reconcile(ctx context.Context, request ctrl.Request) (ctrl.Result, error) {
	ctx = logging.WithContext(ctx, r.logger.With(logging.Instance(request.Namespace, request.Name)))
	credential := &v1alpha1.InstanceCredential{}
	if err := r.client.Get(ctx, request.NamespacedName, credential); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !credential.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil // Kubernetes deletes the Secret, which the credential owns.
	}

	before := credential.DeepCopy()
	existing, err := r.ensureSecret(ctx, credential)
	refused, isRefused := errors.AsType[*refusal](err)
	if err == nil || isRefused {
		updateStatus(credential, existing, refused)
		r.reportRefusal(before, credential, refused)
		err = r.saveStatus(ctx, before, credential)
	}
	if apierrors.IsConflict(err) {
		// Something else changed the object. Look again rather than report an error.
		return ctrl.Result{RequeueAfter: conflictRetryInterval}, nil
	}
	return ctrl.Result{RequeueAfter: resyncInterval}, err
}

// ensureSecret returns the credential's Secret, creating or repairing it if
// necessary. The error is a refusal if a human has to act.
func (r *Reconciler) ensureSecret(ctx context.Context, credential *v1alpha1.InstanceCredential) (*corev1.Secret, error) {
	existing := &corev1.Secret{}
	key := client.ObjectKey{Namespace: credential.Namespace, Name: naming.CredentialsSecret(credential.Name)}
	err := r.client.Get(ctx, key, existing)
	if apierrors.IsNotFound(err) {
		err = r.live.Get(ctx, key, existing)
	}
	if apierrors.IsNotFound(err) {
		return r.createSecret(ctx, credential)
	}
	if err != nil {
		return nil, fmt.Errorf("read the Secret: %w", err)
	}
	if err := checkSecret(existing, credential); err != nil {
		return nil, err
	}
	existing = existing.DeepCopy() // The original belongs to the cache.
	if repairMetadata(existing, credential) {
		if err := r.client.Update(ctx, existing); err != nil {
			return nil, fmt.Errorf("repair the Secret's metadata: %w", err)
		}
		logging.FromContext(ctx, r.logger).Warn("repaired the metadata of the credentials secret")
	}
	return existing, nil
}

func (r *Reconciler) createSecret(ctx context.Context, credential *v1alpha1.InstanceCredential) (*corev1.Secret, error) {
	name := naming.CredentialsSecret(credential.Name)
	if credential.Status.PasswordVersion > 0 {
		return nil, &refusal{"SecretMissing", "Secret " + name + " was deleted. The running instance still uses " +
			"its password, so no new one was generated; put the old one back"}
	}
	password, err := generatePassword(cmp.Or(int(credential.Spec.PasswordLength), defaultPasswordLength))
	if err != nil {
		return nil, err
	}
	created := newSecret(credential, password)
	// Create never overwrites: if the Secret exists after all, this fails.
	if err := r.client.Create(ctx, created); err != nil {
		return nil, fmt.Errorf("create the Secret: %w", err)
	}
	logging.FromContext(ctx, r.logger).Info("generated a password")
	return created, nil
}

// reportRefusal emits an event when a problem appears, not on every reconcile.
func (r *Reconciler) reportRefusal(before, after *v1alpha1.InstanceCredential, refused *refusal) {
	if refused == nil {
		return
	}
	known := meta.FindStatusCondition(before.Status.Conditions, v1alpha1.ConditionSecretReady)
	if known == nil || known.Reason != refused.reason {
		r.recorder.Eventf(after, nil, corev1.EventTypeWarning, refused.reason, "Reconcile", "%s", refused.message)
	}
}

func (r *Reconciler) saveStatus(ctx context.Context, before, after *v1alpha1.InstanceCredential) error {
	if equality.Semantic.DeepEqual(before.Status, after.Status) {
		return nil
	}
	patch := client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
	if err := r.client.Status().Patch(ctx, after, patch); err != nil {
		return fmt.Errorf("update the status: %w", err)
	}
	return nil
}

package credential

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/prometheus/client_golang/prometheus"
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
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	maxConcurrentReconciles = 4 // Key Vault can keep one busy for a while.
	resyncInterval          = 10 * time.Minute
	conflictRetryInterval   = time.Second
)

// Dependencies is what a Reconciler works with.
type Dependencies struct {
	Client client.Client
	// Live must read from the API server and not from a cache: which password is
	// the right one is too important to ask a cache that may be behind.
	Live     client.Reader
	Store    SecretStore
	Config   config.ControllerConfig
	Recorder events.EventRecorder
	Clock    clock.Clock
	Metrics  prometheus.Registerer
	Logger   *zap.Logger
}

// Reconciler gives every InstanceCredential a Secret with a password, replaces the
// password when asked to, and publishes it to Azure Key Vault.
type Reconciler struct {
	client    client.Client
	live      client.Reader
	rotator   *rotator
	publisher *publisher
	recorder  events.EventRecorder
	metrics   *metrics
	logger    *zap.Logger
}

// NewReconciler returns a Reconciler.
func NewReconciler(dependencies Dependencies) *Reconciler {
	return newReconciler(dependencies, network{})
}

func newReconciler(dependencies Dependencies, servers servers) *Reconciler {
	logger := dependencies.Logger.Named("controller.credential")
	return &Reconciler{
		client: dependencies.Client,
		live:   dependencies.Live,
		rotator: &rotator{
			client: dependencies.Client,
			engines: map[string]engine{
				string(instancespec.EngineRedis):     &redisEngine{live: dependencies.Live, servers: servers},
				string(instancespec.EngineDragonfly): &dragonflyEngine{live: dependencies.Live, servers: servers},
			},
			config: dependencies.Config.Credentials,
			clock:  dependencies.Clock,
			logger: logger,
		},
		publisher: &publisher{
			store:         dependencies.Store,
			isEnabled:     dependencies.Config.KeyVault.Enabled,
			clusterName:   dependencies.Config.ClusterName,
			clusterDomain: dependencies.Config.ClusterDomain,
			retries:       newRetries(dependencies.Clock),
			clock:         dependencies.Clock,
			recorder:      dependencies.Recorder,
			logger:        logger,
		},
		recorder: dependencies.Recorder,
		metrics:  newMetrics(dependencies.Metrics),
		logger:   logger,
	}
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
		if apierrors.IsNotFound(err) {
			r.publisher.retries.forget(request.NamespacedName)
			r.metrics.forget(request.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	reconcile := r.reconcile
	if !credential.DeletionTimestamp.IsZero() {
		reconcile = r.finalize
	}
	checkAfter, err := reconcile(ctx, credential)
	r.metrics.observe(credential)
	if apierrors.IsConflict(err) {
		// Something else changed the object. Look again rather than report an error.
		return ctrl.Result{RequeueAfter: conflictRetryInterval}, nil
	}
	return ctrl.Result{RequeueAfter: checkAfter}, err
}

func (r *Reconciler) reconcile(ctx context.Context, credential *v1alpha1.InstanceCredential) (checkAfter time.Duration, err error) {
	if r.publisher.needsFinalizer(credential) { // Before there is anything to delete.
		if err := r.changeFinalizer(ctx, credential, controllerutil.AddFinalizer); err != nil {
			return 0, err
		}
	}
	before := credential.DeepCopy()
	existing, err := r.ensureSecret(ctx, credential)
	refused, isRefused := errors.AsType[*refusal](err)
	progress := progress{checkAfter: obstacleRetryInterval} // Nobody says when a human has acted.
	if err == nil {
		updateVersions(&credential.Status, existing)
		progress, err = r.rotator.advance(ctx, credential, existing)
	}
	if err != nil && !isRefused {
		return 0, err
	}
	updateConditions(credential, refused, progress.obstacle)
	r.publisher.updateCondition(credential)
	updateReady(credential)
	if err := r.saveStatus(ctx, before, credential); err != nil {
		return 0, err
	}
	r.reportRefusal(before, credential, refused)
	r.reportRotation(before, credential)
	if isRefused {
		return progress.checkAfter, nil
	}
	return r.publish(ctx, credential, existing, progress.checkAfter)
}

// publish updates Key Vault. The rest of the status has been saved by then, because
// others wait for it and Azure may take its time.
func (r *Reconciler) publish(
	ctx context.Context, credential *v1alpha1.InstanceCredential, existing *corev1.Secret, checkAfter time.Duration,
) (time.Duration, error) {
	before := credential.DeepCopy()
	if retryAfter := r.publisher.publish(ctx, credential, passwordsOf(existing).current); retryAfter > 0 {
		checkAfter = min(checkAfter, retryAfter)
	}
	r.publisher.updateCondition(credential)
	updateReady(credential)
	if err := r.saveStatus(ctx, before, credential); err != nil {
		return 0, err
	}
	if !r.publisher.isEnabled || r.publisher.needsFinalizer(credential) {
		return checkAfter, nil
	}
	return checkAfter, r.changeFinalizer(ctx, credential, controllerutil.RemoveFinalizer)
}

// finalize lets the credential go once its secret has been deleted from Key Vault.
// Kubernetes deletes the Secret, which the credential owns.
func (r *Reconciler) finalize(ctx context.Context, credential *v1alpha1.InstanceCredential) (checkAfter time.Duration, err error) {
	if !controllerutil.ContainsFinalizer(credential, finalizer) {
		return 0, nil
	}
	before := credential.DeepCopy()
	if retryAfter := r.publisher.retract(ctx, credential); retryAfter > 0 {
		return retryAfter, r.saveStatus(ctx, before, credential)
	}
	err = r.changeFinalizer(ctx, credential, controllerutil.RemoveFinalizer)
	return 0, client.IgnoreNotFound(err) // The cache may not have caught up with an earlier call.
}

// changeFinalizer adds or removes the finalizer.
func (r *Reconciler) changeFinalizer(
	ctx context.Context, credential *v1alpha1.InstanceCredential, change func(client.Object, string) bool,
) error {
	before := credential.DeepCopy()
	if !change(credential, finalizer) {
		return nil
	}
	patch := client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
	if err := r.client.Patch(ctx, credential, patch); err != nil {
		return fmt.Errorf("change the finalizer: %w", err)
	}
	return nil
}

// ensureSecret returns the credential's Secret, creating or repairing it if
// necessary. The error is a refusal if a human has to act.
func (r *Reconciler) ensureSecret(ctx context.Context, credential *v1alpha1.InstanceCredential) (*corev1.Secret, error) {
	existing := &corev1.Secret{}
	key := client.ObjectKey{Namespace: credential.Namespace, Name: naming.CredentialsSecret(credential.Name)}
	err := r.live.Get(ctx, key, existing)
	if apierrors.IsNotFound(err) {
		return r.createSecret(ctx, credential)
	}
	if err != nil {
		return nil, fmt.Errorf("read the Secret: %w", err)
	}
	if err := checkSecret(existing, credential); err != nil {
		return nil, err
	}
	if repairMetadata(existing, credential) {
		if err := r.client.Update(ctx, existing); err != nil {
			return nil, fmt.Errorf("repair the Secret's metadata: %w", err)
		}
		logging.FromContext(ctx, r.logger).Warn("repaired the metadata of the credentials secret")
	}
	return existing, nil
}

func (r *Reconciler) createSecret(ctx context.Context, credential *v1alpha1.InstanceCredential) (*corev1.Secret, error) {
	isLost := credential.Status.PasswordVersion > 0
	if !isLost {
		// The credential may be the one that was deleted, and the Secret with it.
		pods, err := listPods(ctx, r.live, credential, serverLabels(credential))
		if err != nil {
			return nil, err
		}
		isLost = haveStarted(pods)
	}
	if isLost {
		return nil, &refusal{"SecretMissing", "Secret " + naming.CredentialsSecret(credential.Name) + " was deleted. " +
			"The running instance still uses its password, so no new one was generated; put the old one back"}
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

// reportRotation announces the steps of a rotation that others wait for. The
// caller calls it once the status has been saved, since what was not saved happens
// again.
func (r *Reconciler) reportRotation(before, after *v1alpha1.InstanceCredential) {
	report := func(eventType, reason, message string) {
		r.recorder.Eventf(after, nil, eventType, reason, "Rotate", "%s", message)
	}
	if before.Status.AcceptedVersion > 0 && after.Status.AcceptedVersion > before.Status.AcceptedVersion {
		report(corev1.EventTypeNormal, "CredentialsRotated", "the instance accepts the new password")
	}
	if before.Status.Rotation != nil && after.Status.Rotation == nil {
		report(corev1.EventTypeNormal, "RotationFinalized", "the previous password no longer works")
	}
	applied := meta.FindStatusCondition(after.Status.Conditions, v1alpha1.ConditionApplied)
	known := meta.FindStatusCondition(before.Status.Conditions, v1alpha1.ConditionApplied)
	isNews := known == nil || known.Reason != applied.Reason || known.Message != applied.Message
	if applied.Reason == reasonAlreadyInProgress && isNews { // The message names the request.
		report(corev1.EventTypeWarning, applied.Reason, applied.Message)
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

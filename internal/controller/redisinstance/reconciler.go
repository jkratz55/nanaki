package redisinstance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/apply"
	"github.com/jkratz55/nanaki/internal/controller/chart"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/controller/rollout"
	"github.com/jkratz55/nanaki/internal/controller/volume"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	finalizer    = naming.Domain + "/redisinstance"
	fieldManager = "nanaki-controller"

	maxConcurrentReconciles = 4

	// No event tells the Controller that Sentinel has elected another master, or
	// that there is none, so it has to look.
	readyInterval         = time.Minute
	unreadyInterval       = 10 * time.Second
	deletionInterval      = 5 * time.Second
	stepInterval          = 5 * time.Second // between the steps of a rollout
	conflictRetryInterval = time.Second
)

// Dependencies is what a Reconciler works with.
type Dependencies struct {
	Client       client.Client
	Live         client.Reader // bypasses the cache of Client
	Builder      *chart.Builder
	Config       config.ControllerConfig
	Capabilities chart.Capabilities
	Recorder     events.EventRecorder
	Metrics      prometheus.Registerer
	Clock        clock.Clock
	Logger       *zap.Logger
}

// Reconciler keeps the objects of every RedisInstance as its spec wants them.
type Reconciler struct {
	client     client.Client
	certifier  *certifier
	converger  *converger
	observer   *observer
	rollouts   *rollout.Manager
	scaler     *scaler
	terminator *terminator
	recorder   events.EventRecorder
	metrics    *metrics
	clock      clock.Clock
	logger     *zap.Logger
	stallRetry time.Duration
}

// NewReconciler returns a Reconciler.
func NewReconciler(dependencies Dependencies) *Reconciler {
	return newReconciler(dependencies, sentinelEngine{})
}

func newReconciler(dependencies Dependencies, engine engine) *Reconciler {
	kube, logger := dependencies.Client, dependencies.Logger.Named("controller.redisinstance")
	reader := lookup{client: kube, live: dependencies.Live}
	applier := apply.NewApplier(kube, fieldManager)
	observer := &observer{
		lookup: reader, engine: engine, clusterDomain: dependencies.Config.ClusterDomain,
		hasCertManager: dependencies.Capabilities.Certificates,
	}
	certifier := &certifier{
		client: kube, lookup: reader, builder: dependencies.Builder, applier: applier,
		clusterDomain: dependencies.Config.ClusterDomain, hasCertManager: dependencies.Capabilities.Certificates,
	}
	rollouts := rollout.NewManager(rollout.Dependencies{
		Client: kube, Failover: engine.Failover, Config: dependencies.Config.Rollout, Recorder: dependencies.Recorder,
		Metrics: dependencies.Metrics, Clock: dependencies.Clock, Logger: dependencies.Logger,
	})
	scaler := &scaler{
		client: kube, lookup: reader, observer: observer, applier: applier, engine: engine, rollouts: rollouts,
		retryInterval: dependencies.Config.Rollout.StallRetryInterval,
	}
	return &Reconciler{
		client:    kube,
		certifier: certifier,
		converger: &converger{
			client: kube, lookup: reader, builder: dependencies.Builder, applier: applier, certifier: certifier, scaler: scaler,
			expander: volume.NewExpander(kube, dependencies.Live, dependencies.Recorder, dependencies.Logger),
			config:   dependencies.Config, capabilities: dependencies.Capabilities,
			recorder: dependencies.Recorder, clock: dependencies.Clock, logger: logger,
		},
		observer:   observer,
		rollouts:   rollouts,
		scaler:     scaler,
		stallRetry: dependencies.Config.Rollout.StallRetryInterval,
		terminator: &terminator{client: kube, lookup: reader, certifier: certifier},
		recorder:   dependencies.Recorder,
		metrics:    newMetrics(dependencies.Metrics, dependencies.Builder.ChartVersion()),
		clock:      dependencies.Clock,
		logger:     logger,
	}
}

// SetupWithManager registers the reconciler and what it watches (SPEC §8.1).
func (r *Reconciler) SetupWithManager(manager ctrl.Manager) error {
	// Changes of the status are the Reconciler's own.
	relevant := predicate.Or(predicate.GenerationChangedPredicate{}, predicate.AnnotationChangedPredicate{})
	setup := ctrl.NewControllerManagedBy(manager).
		For(&v1alpha1.RedisInstance{}, builder.WithPredicates(relevant)).
		Owns(&appsv1.StatefulSet{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&corev1.ConfigMap{}).
		Owns(&corev1.ServiceAccount{}).
		Owns(&corev1.Secret{}).
		Owns(&policyv1.PodDisruptionBudget{}).
		Owns(&networkingv1.NetworkPolicy{}).
		Owns(&v1alpha1.InstanceCredential{}).
		Watches(&corev1.Pod{}, handler.EnqueueRequestsFromMapFunc(instanceOfPod)).
		Watches(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(instanceOfCertificateSecret)).
		WithOptions(controller.Options{MaxConcurrentReconciles: maxConcurrentReconciles})
	if r.certifier.hasCertManager { // The API server refuses to watch a kind it does not know.
		setup = setup.Owns(foreignapi.NewCertificate())
	}
	return setup.Complete(r)
}

// Reconcile implements reconcile.Reconciler.
func (r *Reconciler) Reconcile(ctx context.Context, request ctrl.Request) (ctrl.Result, error) {
	ctx = logging.WithContext(ctx, r.logger.With(logging.Instance(request.Namespace, request.Name)))
	instance := &v1alpha1.RedisInstance{}
	if err := r.client.Get(ctx, request.NamespacedName, instance); err != nil {
		if apierrors.IsNotFound(err) {
			r.metrics.forget(request.NamespacedName)
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, fmt.Errorf("read the RedisInstance: %w", err)
	}
	result, err := r.reconcile(ctx, instance)
	if apierrors.IsConflict(err) {
		// Something else changed the object. Look again rather than report an error.
		return ctrl.Result{RequeueAfter: conflictRetryInterval}, nil
	}
	return result, err
}

func (r *Reconciler) reconcile(ctx context.Context, instance *v1alpha1.RedisInstance) (ctrl.Result, error) {
	if !instance.DeletionTimestamp.IsZero() {
		return r.finalize(ctx, instance)
	}
	if err := r.addFinalizer(ctx, instance); err != nil {
		return ctrl.Result{}, err
	}

	before := instance.DeepCopy()
	remark, convergeErr := r.converger.converge(ctx, instance)
	r.recordOutcome(ctx, instance, remark, convergeErr)
	observed, err := r.observer.observe(ctx, instance)
	if err != nil {
		return ctrl.Result{}, errors.Join(convergeErr, err)
	}
	observed.certificateRemark = remark
	var advanceErr error
	if convergeErr == nil {
		advanceErr = r.advance(ctx, instance, observed)
	}
	summarise(instance, observed, r.clock.Now())
	if err := r.saveStatus(ctx, before, instance); err != nil {
		return ctrl.Result{}, err
	}
	r.rollouts.Report(ctx, instance, before.Status.Rollout)
	if advanceErr != nil {
		return ctrl.Result{}, advanceErr
	}
	isCleaningUp := false
	if convergeErr == nil {
		if isCleaningUp, err = r.scaler.cleanUp(ctx, instance, observed); err != nil {
			return ctrl.Result{}, err
		}
	}
	return r.next(instance, convergeErr, isCleaningUp)
}

// advance replaces outdated pods, one step at a time.
func (r *Reconciler) advance(ctx context.Context, instance *v1alpha1.RedisInstance, observed observation) error {
	if observed.statefulSet == nil {
		return nil
	}
	return r.rollouts.Advance(ctx, instance, rollout.Observation{
		StatefulSet: observed.statefulSet, Pods: observed.pods, Roles: observed.roles, Cluster: observed.cluster,
	})
}

// next says when to look at the instance again.
func (r *Reconciler) next(instance *v1alpha1.RedisInstance, convergeErr error, isCleaningUp bool) (ctrl.Result, error) {
	stopped, halted := errors.AsType[*halt](convergeErr)
	rollout := instance.Status.Rollout
	switch {
	case convergeErr != nil && !halted:
		return ctrl.Result{}, convergeErr
	case instance.Spec.Paused:
		return ctrl.Result{}, nil
	case halted && stopped.retryAfter > 0:
		return ctrl.Result{RequeueAfter: stopped.retryAfter}, nil
	case rollout != nil && rollout.State == v1alpha1.RolloutStalled:
		return ctrl.Result{RequeueAfter: r.stallRetry}, nil
	case rollout != nil || isCleaningUp:
		return ctrl.Result{RequeueAfter: stepInterval}, nil
	case meta.IsStatusConditionTrue(instance.Status.Conditions, v1alpha1.ConditionReady):
		return ctrl.Result{RequeueAfter: readyInterval}, nil
	default:
		return ctrl.Result{RequeueAfter: unreadyInterval}, nil
	}
}

// finalize removes the finalizer once everything is gone. The instance exists
// until then, so that its name cannot be used again too early.
func (r *Reconciler) finalize(ctx context.Context, instance *v1alpha1.RedisInstance) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(instance, finalizer) {
		return ctrl.Result{}, nil
	}
	before := instance.DeepCopy()
	instance.Status.Phase = v1alpha1.PhaseTerminating
	if err := r.saveStatus(ctx, before, instance); err != nil {
		return ctrl.Result{}, err
	}
	logger := logging.FromContext(ctx, r.logger)
	waitingFor, err := r.terminator.terminate(ctx, instance)
	if err != nil {
		return ctrl.Result{}, err
	}
	if waitingFor != "" {
		logger.Debug("waiting for deletion", zap.String("step", waitingFor))
		before = instance.DeepCopy()
		setCondition(instance, v1alpha1.ConditionReady, metav1.ConditionFalse, "Terminating", "waiting for Kubernetes to delete the "+waitingFor)
		if err := r.saveStatus(ctx, before, instance); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: deletionInterval}, nil
	}
	before = instance.DeepCopy()
	controllerutil.RemoveFinalizer(instance, finalizer)
	patch := client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
	if err := r.client.Patch(ctx, instance, patch); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil // The cache had not caught up with an earlier call.
		}
		return ctrl.Result{}, fmt.Errorf("remove the finalizer: %w", err)
	}
	r.metrics.forget(client.ObjectKeyFromObject(instance))
	logger.Info("deleted the instance")
	return ctrl.Result{}, nil
}

func (r *Reconciler) addFinalizer(ctx context.Context, instance *v1alpha1.RedisInstance) error {
	before := instance.DeepCopy()
	if !controllerutil.AddFinalizer(instance, finalizer) {
		return nil
	}
	patch := client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
	if err := r.client.Patch(ctx, instance, patch); err != nil {
		return fmt.Errorf("add the finalizer: %w", err)
	}
	return nil
}

// recordOutcome sets the condition Reconciled. A problem a human has to solve
// also becomes an event, once.
func (r *Reconciler) recordOutcome(ctx context.Context, instance *v1alpha1.RedisInstance, remark string, err error) {
	previous := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReconciled).DeepCopy()
	if err == nil {
		instance.Status.ObservedGeneration = instance.Generation
		setCondition(instance, v1alpha1.ConditionReconciled, metav1.ConditionTrue, "Applied", remark)
		if remark != "" && (previous == nil || previous.Message == "") {
			r.recorder.Eventf(instance, nil, corev1.EventTypeWarning, "CertificateNotApplied", "Reconcile", "%s", remark)
			logging.FromContext(ctx, r.logger).Warn("the instance goes on with the certificate it has", zap.String("detail", remark))
		}
		return
	}
	reason, message := "ApplyFailed", err.Error()
	stopped, halted := errors.AsType[*halt](err)
	if halted {
		reason, message = stopped.reason, stopped.message
	}
	isNews := previous == nil || previous.Reason != reason
	setCondition(instance, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reason, message)
	if halted && stopped.needsHuman && isNews {
		r.recorder.Eventf(instance, nil, corev1.EventTypeWarning, reason, "Reconcile", "%s", message)
		logging.FromContext(ctx, r.logger).Warn("the instance cannot be reconciled",
			zap.String("reason", reason), zap.String("detail", message))
	}
}

func (r *Reconciler) saveStatus(ctx context.Context, before, after *v1alpha1.RedisInstance) error {
	r.metrics.setPhase(client.ObjectKeyFromObject(after), after.Status.Phase)
	if equality.Semantic.DeepEqual(before.Status, after.Status) {
		return nil
	}
	patch := client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
	if err := r.client.Status().Patch(ctx, after, patch); err != nil {
		return fmt.Errorf("update the status: %w", err)
	}
	if before.Status.Phase != after.Status.Phase {
		logging.FromContext(ctx, r.logger).Info("the phase changed",
			zap.String("from", string(before.Status.Phase)), zap.String("to", string(after.Status.Phase)))
	}
	return nil
}

// instanceOfPod finds the instance a pod belongs to by its labels, since the pod
// is owned by the StatefulSet and not by the instance.
func instanceOfPod(_ context.Context, pod client.Object) []reconcile.Request {
	return instanceOf(pod)
}

// instanceOfCertificateSecret finds the instance whose certificate cert-manager
// has written. cert-manager labels the Secret, but does not make it an owned one.
func instanceOfCertificateSecret(_ context.Context, issued client.Object) []reconcile.Request {
	if issued.GetName() != naming.CertificateSecret(issued.GetLabels()[naming.LabelInstance]) {
		return nil
	}
	return instanceOf(issued)
}

// instanceOf returns the Redis instance that an object's labels name.
func instanceOf(object client.Object) []reconcile.Request {
	labels := object.GetLabels()
	name := labels[naming.LabelInstance]
	if name == "" || labels[naming.LabelEngine] != string(instancespec.EngineRedis) {
		return nil
	}
	return []reconcile.Request{{NamespacedName: client.ObjectKey{Namespace: object.GetNamespace(), Name: name}}}
}

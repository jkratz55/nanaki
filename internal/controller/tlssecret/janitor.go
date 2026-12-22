package tlssecret

import (
	"context"
	"fmt"
	"slices"
	"time"

	"go.uber.org/zap"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	// gracePeriod is how long a Certificate must have been gone. It may only have
	// been replaced.
	gracePeriod = 2 * time.Minute

	annotationCertificateName = "cert-manager.io/certificate-name"
)

// Janitor deletes the Secrets of Certificates that no longer exist. It must only
// run where cert-manager is installed.
type Janitor struct {
	client client.Client
	live   client.Reader
	clock  clock.Clock
	logger *zap.Logger

	// orphans says since when a Secret has been without its Certificate. It needs
	// no lock, because there is only one worker. Starting again after a restart of
	// the Controller only delays the deletion.
	orphans map[types.NamespacedName]orphan
}

type orphan struct {
	uid   types.UID
	since time.Time
}

// NewJanitor returns a Janitor. live must read from the API server and not from a
// cache, so that no Certificate is overlooked.
func NewJanitor(kube client.Client, live client.Reader, clock clock.Clock, logger *zap.Logger) *Janitor {
	return &Janitor{
		client: kube, live: live, clock: clock, logger: logger.Named("controller.tlssecret"),
		orphans: map[types.NamespacedName]orphan{},
	}
}

// SetupWithManager registers the janitor and what it watches.
func (j *Janitor) SetupWithManager(manager ctrl.Manager) error {
	candidates := predicate.NewPredicateFuncs(func(object client.Object) bool {
		issued, ok := object.(*corev1.Secret)
		return ok && isCandidate(issued)
	})
	return ctrl.NewControllerManagedBy(manager).
		Named("tlssecret").
		For(&corev1.Secret{}, builder.WithPredicates(candidates)).
		Watches(foreignapi.NewCertificate(), handler.EnqueueRequestsFromMapFunc(secretOfCertificate)).
		WithOptions(controller.Options{MaxConcurrentReconciles: 1}).
		Complete(j)
}

// isCandidate reports whether a Secret was written by cert-manager for one of
// Nanaki's instances. With an owner Kubernetes deletes it.
func isCandidate(issued *corev1.Secret) bool {
	return issued.Type == corev1.SecretTypeTLS &&
		issued.Labels[naming.LabelManagedBy] == naming.ManagedByNanaki &&
		issued.Annotations[annotationCertificateName] != "" &&
		len(issued.OwnerReferences) == 0
}

func secretOfCertificate(_ context.Context, object client.Object) []reconcile.Request {
	content, ok := object.(*unstructured.Unstructured)
	if !ok {
		return nil
	}
	name, _, _ := unstructured.NestedString(content.Object, "spec", "secretName")
	if name == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: client.ObjectKey{Namespace: object.GetNamespace(), Name: name}}}
}

// Reconcile implements reconcile.Reconciler.
func (j *Janitor) Reconcile(ctx context.Context, request ctrl.Request) (ctrl.Result, error) {
	issued := &corev1.Secret{}
	if err := j.client.Get(ctx, request.NamespacedName, issued); err != nil {
		delete(j.orphans, request.NamespacedName)
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	hasCertificate := true
	if isCandidate(issued) {
		var err error
		if hasCertificate, err = j.hasCertificate(ctx, issued); err != nil {
			return ctrl.Result{}, err
		}
	}
	if hasCertificate {
		delete(j.orphans, request.NamespacedName)
		return ctrl.Result{}, nil
	}
	if remaining := j.remaining(issued); remaining > 0 {
		return ctrl.Result{RequeueAfter: remaining}, nil
	}
	isMounted, err := j.isMounted(ctx, issued)
	if err != nil {
		return ctrl.Result{}, err
	}
	if isMounted {
		return ctrl.Result{RequeueAfter: gracePeriod}, nil
	}
	return ctrl.Result{}, j.delete(ctx, issued)
}

// hasCertificate asks for a list, because that fails if cert-manager has just been
// uninstalled. Getting the Certificate would find nothing, as if it alone had been
// deleted, and the keys of every instance would follow.
func (j *Janitor) hasCertificate(ctx context.Context, issued *corev1.Secret) (bool, error) {
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(foreignapi.CertificateGVK.GroupVersion().WithKind(foreignapi.CertificateGVK.Kind + "List"))
	err := j.live.List(ctx, list, client.InNamespace(issued.Namespace),
		client.MatchingFields{"metadata.name": issued.Annotations[annotationCertificateName]})
	if err != nil {
		return false, fmt.Errorf("look for the Certificate: %w", err)
	}
	return len(list.Items) > 0, nil
}

// remaining returns how much of the grace period is left.
func (j *Janitor) remaining(issued *corev1.Secret) time.Duration {
	key, now := client.ObjectKeyFromObject(issued), j.clock.Now()
	known, ok := j.orphans[key]
	if !ok || known.uid != issued.UID {
		known = orphan{uid: issued.UID, since: now}
		j.orphans[key] = known
	}
	return gracePeriod - now.Sub(known.since)
}

// isMounted reports whether a pod of the instance uses the Secret. It could not
// start again without it.
func (j *Janitor) isMounted(ctx context.Context, issued *corev1.Secret) (bool, error) {
	pods := &corev1.PodList{}
	err := j.client.List(ctx, pods, client.InNamespace(issued.Namespace),
		client.MatchingLabels{naming.LabelInstance: issued.Labels[naming.LabelInstance]})
	if err != nil {
		return false, fmt.Errorf("list the pods of the instance: %w", err)
	}
	return slices.ContainsFunc(pods.Items, func(pod corev1.Pod) bool {
		return slices.ContainsFunc(pod.Spec.Volumes, func(volume corev1.Volume) bool {
			return volume.Secret != nil && volume.Secret.SecretName == issued.Name
		})
	}), nil
}

func (j *Janitor) delete(ctx context.Context, issued *corev1.Secret) error {
	// cert-manager may have written it again since it was read.
	unchanged := client.Preconditions{UID: &issued.UID, ResourceVersion: &issued.ResourceVersion}
	err := j.client.Delete(ctx, issued, unchanged)
	if apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
		return nil // A change makes it come up again.
	}
	if err != nil {
		return fmt.Errorf("delete the Secret: %w", err)
	}
	j.logger.Info("deleted the TLS secret of a certificate that no longer exists",
		zap.String("namespace", issued.Namespace), zap.String("secret", issued.Name))
	return nil
}

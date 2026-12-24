package credential

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	obstacleRetryInterval = 30 * time.Second // while something keeps a rotation from going on
	finalizingInterval    = 15 * time.Second // while pods are being replaced
)

// Reasons of the condition Applied. The Agent shows them to whoever waits.
const (
	reasonWaitingForInstance = "WaitingForInstance"
	reasonPartiallyApplied   = "PartiallyApplied"
	reasonAlreadyInProgress  = "RotationAlreadyInProgress"
)

// phaseIdle is the phase of a credential that is not being rotated.
const phaseIdle v1alpha1.RotationPhase = ""

// obstacle is what keeps a rotation from going on. It is shown as the condition
// Applied.
type obstacle struct {
	reason  string
	message string
}

// progress is where a rotation stands.
type progress struct {
	obstacle   *obstacle // nil if there is none
	checkAfter time.Duration
}

// engine applies passwords to the running servers of an instance. Every method can
// be repeated.
type engine interface {
	// blocker says why the instance cannot take a new password now. It returns ""
	// if it can.
	blocker(ctx context.Context, credential *v1alpha1.InstanceCredential) (string, error)
	// introduce makes every server accept the next password as well.
	introduce(ctx context.Context, credential *v1alpha1.InstanceCredential, known passwords) error
	// switchOver makes every server accept and use the current password.
	switchOver(ctx context.Context, credential *v1alpha1.InstanceCredential, known passwords) error
	// restore does the same for servers that have been restarted meanwhile. If
	// keepPrevious is set, it also makes them accept the previous password.
	restore(ctx context.Context, credential *v1alpha1.InstanceCredential, known passwords, keepPrevious bool) error
	// isUnused reports whether nothing that belongs to the instance connects to the servers
	// with an older password than that of the given version.
	isUnused(ctx context.Context, credential *v1alpha1.InstanceCredential, version int64) (bool, error)
	// hasForgotten reports whether every server accepts only the password of the
	// given version.
	hasForgotten(ctx context.Context, credential *v1alpha1.InstanceCredential, version int64) (bool, error)
	// hasGracePeriod says whether servers can accept two passwords.
	hasGracePeriod() bool
}

// rotator replaces the password of a running instance (SPEC §8.9.2, §8.9.3).
type rotator struct {
	client  client.Client
	engines map[string]engine
	config  config.CredentialsConfig
	clock   clock.Clock
	logger  *zap.Logger
}

// phaseOf derives the phase of a rotation from what has been achieved, so that it
// goes on where it was if the Controller is stopped at any point.
func phaseOf(status v1alpha1.InstanceCredentialStatus, known passwords) v1alpha1.RotationPhase {
	switch {
	case !known.next.IsEmpty() || status.AcceptedVersion < status.PasswordVersion:
		return v1alpha1.RotationApplying
	case status.FinalizedVersion < status.PasswordVersion:
		return v1alpha1.RotationDualPassword
	case !known.previous.IsEmpty():
		return v1alpha1.RotationFinalizing
	default:
		return phaseIdle
	}
}

// advance takes a rotation as far as it can go now, starting one if it has been
// requested. It changes the Secret, and the status in memory. An error means that
// Kubernetes did not answer as expected; trouble with the instance is an obstacle.
func (r *rotator) advance(ctx context.Context, credential *v1alpha1.InstanceCredential, existing *corev1.Secret) (progress, error) {
	engine := r.engines[credential.Spec.Engine]
	status := &credential.Status
	if phaseOf(*status, passwordsOf(existing)) == phaseIdle {
		status.Rotation = nil
		if !isRequested(credential) {
			return progress{checkAfter: resyncInterval}, nil
		}
		blocker, err := engine.blocker(ctx, credential)
		if err != nil {
			return progress{}, err
		}
		if blocker != "" {
			return progress{&obstacle{reasonWaitingForInstance, blocker}, obstacleRetryInterval}, nil
		}
		if err := r.generate(ctx, credential, existing); err != nil {
			return progress{}, err
		}
	}
	result, err := r.proceed(ctx, engine, credential, existing)
	if err != nil {
		return progress{}, err
	}
	phase := phaseOf(*status, passwordsOf(existing))
	if phase == phaseIdle {
		status.Rotation = nil
	} else {
		status.Rotation.Phase = phase
	}
	if isRequested(credential) && result.obstacle == nil {
		if phase == phaseIdle {
			result.checkAfter = conflictRetryInterval // It has waited long enough.
		} else {
			result.obstacle = &obstacle{reasonAlreadyInProgress, "the password is still being replaced; the request of " +
				credential.Annotations[naming.AnnotationRotateRequestedAt] + " has to wait until that is done"}
		}
	}
	return result, nil
}

// isRequested reports whether there is a request that has not produced a password.
func isRequested(credential *v1alpha1.InstanceCredential) bool {
	request := credential.Annotations[naming.AnnotationRotateRequestedAt]
	return request != "" && request != credential.Status.ObservedRotationRequest
}

func (r *rotator) generate(ctx context.Context, credential *v1alpha1.InstanceCredential, existing *corev1.Secret) error {
	next, err := generatePassword(cmp.Or(int(credential.Spec.PasswordLength), defaultPasswordLength))
	if err != nil {
		return err
	}
	request := credential.Annotations[naming.AnnotationRotateRequestedAt]
	storeNext(existing, next, request)
	if err := r.saveSecret(ctx, existing); err != nil {
		return err
	}
	credential.Status.ObservedRotationRequest = request
	logging.FromContext(ctx, r.logger).Info("started a rotation", zap.String("request", request))
	return nil
}

// proceed takes the steps of a rotation that is in progress until it has to wait.
func (r *rotator) proceed(
	ctx context.Context, engine engine, credential *v1alpha1.InstanceCredential, existing *corev1.Secret,
) (progress, error) {
	status := &credential.Status
	if status.Rotation == nil {
		status.Rotation = &v1alpha1.RotationStatus{}
	}
	status.Rotation.Message = ""
	if phaseOf(*status, passwordsOf(existing)) == v1alpha1.RotationApplying {
		failure, err := r.apply(ctx, engine, credential, existing)
		if err != nil {
			return progress{}, err
		}
		if failure != nil {
			status.Rotation.Message = failure.Error()
			return progress{&obstacle{reasonPartiallyApplied, failure.Error()}, obstacleRetryInterval}, nil
		}
	}
	if phaseOf(*status, passwordsOf(existing)) == v1alpha1.RotationDualPassword {
		if remaining := r.remainingGrace(status.Rotation); remaining > 0 {
			r.restore(ctx, engine, credential, passwordsOf(existing), true)
			return progress{checkAfter: min(remaining, r.config.DualPasswordCheckInterval)}, nil
		}
		// The time is up, but HAProxy would lose every server if it still had the old password.
		isUnused, err := engine.isUnused(ctx, credential, status.PasswordVersion)
		if err != nil {
			return progress{}, err
		}
		if !isUnused {
			status.Rotation.Message = "HAProxy pods still use the previous password, so it stays valid until they have been replaced"
			r.restore(ctx, engine, credential, passwordsOf(existing), true)
			return progress{checkAfter: r.config.DualPasswordCheckInterval}, nil
		}
		status.FinalizedVersion = status.PasswordVersion // This makes the RedisInstance replace its pods.
		logging.FromContext(ctx, r.logger).Info("the grace period of the previous password has ended")
	}
	return r.finalize(ctx, engine, credential, existing)
}

// apply brings the next password into use. The first result says which servers
// could not be reached.
func (r *rotator) apply(
	ctx context.Context, engine engine, credential *v1alpha1.InstanceCredential, existing *corev1.Secret,
) (failure, err error) {
	status := &credential.Status
	logger := logging.FromContext(ctx, r.logger)
	if known := passwordsOf(existing); !known.next.IsEmpty() {
		if err := engine.introduce(ctx, credential, known); err != nil {
			logger.Warn("not every server accepts the next password yet", zap.Error(err))
			return err, nil
		}
		promoteNext(existing)
		if err := r.saveSecret(ctx, existing); err != nil {
			return nil, err
		}
		status.PasswordVersion = passwordVersion(existing)
	}
	if err := engine.switchOver(ctx, credential, passwordsOf(existing)); err != nil {
		logger.Warn("not every server uses the new password yet", zap.Error(err))
		return err, nil
	}
	now := r.clock.Now()
	status.AcceptedVersion = status.PasswordVersion
	status.LastRotatedAt = &metav1.Time{Time: now}
	status.Rotation.FinalizeAfter = nil
	if engine.hasGracePeriod() {
		status.Rotation.FinalizeAfter = &metav1.Time{Time: now.Add(r.config.RotationGracePeriod)}
	} else {
		status.FinalizedVersion = status.PasswordVersion
	}
	logger.Info("the instance uses the new password", zap.Int64("version", status.PasswordVersion))
	return nil, nil
}

// remainingGrace returns how long the previous password has to keep working.
func (r *rotator) remainingGrace(rotation *v1alpha1.RotationStatus) time.Duration {
	if rotation.FinalizeAfter == nil { // The status has been lost.
		rotation.FinalizeAfter = &metav1.Time{Time: r.clock.Now().Add(r.config.RotationGracePeriod)}
	}
	return rotation.FinalizeAfter.Sub(r.clock.Now())
}

// restore gives servers that were restarted the passwords they lack. One that
// cannot be reached is probably just starting; the next check will find it.
func (r *rotator) restore(
	ctx context.Context, engine engine, credential *v1alpha1.InstanceCredential, known passwords, keepPrevious bool,
) {
	if err := engine.restore(ctx, credential, known, keepPrevious); err != nil {
		credential.Status.Rotation.Message = err.Error()
		logging.FromContext(ctx, r.logger).Debug("could not check the passwords of every server", zap.Error(err))
	}
}

// finalize deletes the previous password once no server depends on it.
func (r *rotator) finalize(
	ctx context.Context, engine engine, credential *v1alpha1.InstanceCredential, existing *corev1.Secret,
) (progress, error) {
	waiting := progress{checkAfter: finalizingInterval}
	isDone, err := engine.hasForgotten(ctx, credential, credential.Status.PasswordVersion)
	if err != nil {
		return progress{}, err
	}
	if !isDone {
		// A server that has not been replaced but restarted may know only the previous
		// password. Those that were replaced must not learn it again.
		r.restore(ctx, engine, credential, passwordsOf(existing), false)
		return waiting, nil
	}
	if passwordsOf(existing).previous.IsEmpty() {
		return progress{checkAfter: resyncInterval}, nil
	}
	delete(existing.Data, v1alpha1.SecretKeyPreviousPassword)
	if err := r.saveSecret(ctx, existing); err != nil {
		return progress{}, err
	}
	logging.FromContext(ctx, r.logger).Info("completed the rotation")
	return progress{checkAfter: resyncInterval}, nil
}

// saveSecret fails with a conflict if anybody has changed the Secret since it was
// read.
func (r *rotator) saveSecret(ctx context.Context, changed *corev1.Secret) error {
	if err := r.client.Update(ctx, changed); err != nil {
		return fmt.Errorf("update the Secret: %w", err)
	}
	return nil
}

package credential

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/naming"
)

// updateConditions derives the conditions of credential. refused is the reason
// there is no usable Secret, and holdup what keeps a rotation from going on.
func updateConditions(credential *v1alpha1.InstanceCredential, refused *refusal, holdup *obstacle) {
	credential.Status.ObservedGeneration = credential.Generation
	if refused != nil {
		setCondition(credential, v1alpha1.ConditionSecretReady, metav1.ConditionFalse, refused.reason, refused.message)
	} else {
		setCondition(credential, v1alpha1.ConditionSecretReady, metav1.ConditionTrue, "Available", "")
	}
	updateApplied(credential, holdup)
	updateKeyVaultSynced(credential)
	updateReady(credential)
}

// updateVersions copies what the Secret says into the status. If the status has
// been lost, it starts again: an engine reads the current password from the Secret
// when it starts, so there is something to apply only if a rotation has not ended.
func updateVersions(status *v1alpha1.InstanceCredentialStatus, existing *corev1.Secret) {
	version := passwordVersion(existing)
	status.PasswordVersion = version
	// A Secret that was put back by hand does not know the last request, which must
	// not be taken for a new one.
	if request := existing.Annotations[naming.AnnotationRotationRequest]; request != "" {
		status.ObservedRotationRequest = request
	}
	if status.AcceptedVersion > 0 {
		return
	}
	if !passwordsOf(existing).previous.IsEmpty() {
		version = max(version-1, firstPasswordVersion)
	}
	status.AcceptedVersion = version
	status.FinalizedVersion = version
}

func updateApplied(credential *v1alpha1.InstanceCredential, holdup *obstacle) {
	status := credential.Status
	if holdup != nil {
		setCondition(credential, v1alpha1.ConditionApplied, metav1.ConditionFalse, holdup.reason, holdup.message)
		return
	}
	if status.PasswordVersion > 0 && status.AcceptedVersion == status.PasswordVersion {
		setCondition(credential, v1alpha1.ConditionApplied, metav1.ConditionTrue, "Applied", "")
		return
	}
	setCondition(credential, v1alpha1.ConditionApplied, metav1.ConditionFalse, "Pending",
		fmt.Sprintf("the instance accepts password version %d, the Secret holds version %d", status.AcceptedVersion, status.PasswordVersion))
}

// updateKeyVaultSynced is honest about Key Vault not being implemented (WP-17), so
// that nobody waits for a secret to appear there.
func updateKeyVaultSynced(credential *v1alpha1.InstanceCredential) {
	if credential.Spec.KeyVault == nil {
		meta.RemoveStatusCondition(&credential.Status.Conditions, v1alpha1.ConditionKeyVaultSynced)
		return
	}
	setCondition(credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, "NotImplemented",
		"this version of the Controller does not publish passwords to Key Vault")
}

// updateReady summarises the other conditions.
func updateReady(credential *v1alpha1.InstanceCredential) {
	for _, name := range []string{v1alpha1.ConditionSecretReady, v1alpha1.ConditionApplied, v1alpha1.ConditionKeyVaultSynced} {
		condition := meta.FindStatusCondition(credential.Status.Conditions, name)
		if condition != nil && condition.Status != metav1.ConditionTrue {
			setCondition(credential, v1alpha1.ConditionReady, metav1.ConditionFalse, condition.Reason, condition.Message)
			return
		}
	}
	setCondition(credential, v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready", "")
}

func setCondition(credential *v1alpha1.InstanceCredential, name string, status metav1.ConditionStatus, reason, message string) {
	meta.SetStatusCondition(&credential.Status.Conditions, metav1.Condition{
		Type: name, Status: status, Reason: reason, Message: message, ObservedGeneration: credential.Generation,
	})
}

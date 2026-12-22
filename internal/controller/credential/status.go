package credential

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
)

// updateStatus derives the status of credential from its Secret, or from the
// reason there is no usable one.
func updateStatus(credential *v1alpha1.InstanceCredential, existing *corev1.Secret, refused *refusal) {
	credential.Status.ObservedGeneration = credential.Generation
	if refused != nil {
		setCondition(credential, v1alpha1.ConditionSecretReady, metav1.ConditionFalse, refused.reason, refused.message)
	} else {
		setCondition(credential, v1alpha1.ConditionSecretReady, metav1.ConditionTrue, "Available", "")
		updateVersions(&credential.Status, passwordVersion(existing))
	}
	updateApplied(credential)
	updateKeyVaultSynced(credential)
	updateReady(credential)
}

func updateVersions(status *v1alpha1.InstanceCredentialStatus, version int64) {
	status.PasswordVersion = version
	// An engine reads its first password from the Secret when it starts, so there
	// is nothing to apply.
	if version == firstPasswordVersion && status.AcceptedVersion == 0 {
		status.AcceptedVersion = version
		status.FinalizedVersion = version
	}
}

func updateApplied(credential *v1alpha1.InstanceCredential) {
	status := credential.Status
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

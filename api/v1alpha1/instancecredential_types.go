package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Condition types of an InstanceCredential, in addition to ConditionReady.
const (
	ConditionSecretReady    = "SecretReady"
	ConditionApplied        = "Applied"
	ConditionKeyVaultSynced = "KeyVaultSynced"
)

// Keys of the Secret an InstanceCredential produces. The previous and the next
// password are present only while a rotation is in progress.
const (
	SecretKeyPassword         = "password"
	SecretKeyPreviousPassword = "previous-password"
	// SecretKeyNextPassword holds a new password until every Redis server
	// accepts it. Until then nothing may use it.
	SecretKeyNextPassword = "next-password"
)

// InstanceCredentialSpec asks the Controller to generate and own the password of
// one instance.
//
// There is deliberately no field for the Secret's name: it is always derived from
// the resource's own name. If it could be chosen, one InstanceCredential in a
// shared namespace could lay claim to another instance's Secret.
type InstanceCredentialSpec struct {
	// Engine of the instance. Immutable.
	// +kubebuilder:validation:Enum=redis;dragonfly
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="engine is immutable"
	Engine string `json:"engine"`

	// InstanceName is the RedisInstance or Dragonfly resource in the same
	// namespace that uses the password. Immutable.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="instanceName is immutable"
	InstanceName string `json:"instanceName"`

	// PasswordLength in characters, which are letters and digits only.
	// +kubebuilder:default=32
	// +kubebuilder:validation:Minimum=24
	// +kubebuilder:validation:Maximum=128
	// +optional
	PasswordLength int32 `json:"passwordLength,omitempty"`

	// KeyVault publishes the password to Azure Key Vault when set.
	// +optional
	KeyVault *KeyVaultSpec `json:"keyVault,omitempty"`
}

// InstanceCredentialStatus is the observed state of an InstanceCredential. The
// password version it reports is copied from the Secret, which is authoritative.
type InstanceCredentialStatus struct {
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// PasswordVersion counts the passwords generated so far, starting at 1.
	// +optional
	PasswordVersion int64 `json:"passwordVersion,omitempty"`

	// AcceptedVersion is the newest password version the running engine accepts.
	// During a Redis grace period it accepts the previous one as well.
	// +optional
	AcceptedVersion int64 `json:"acceptedVersion,omitempty"`

	// FinalizedVersion is the newest password version whose grace period has
	// ended. When it advances, Redis pods are restarted and the previous password
	// stops working.
	// +optional
	FinalizedVersion int64 `json:"finalizedVersion,omitempty"`

	// Rotation describes the rotation in progress, if any. While it is set no
	// other rotation can start.
	// +optional
	Rotation *RotationStatus `json:"rotation,omitempty"`

	// ObservedRotationRequest is the rotate-requested-at annotation last acted on.
	// +optional
	ObservedRotationRequest string `json:"observedRotationRequest,omitempty"`

	// +optional
	LastRotatedAt *metav1.Time `json:"lastRotatedAt,omitempty"`

	// KeyVault records where the password was last published.
	// +optional
	KeyVault *KeyVaultStatus `json:"keyVault,omitempty"`
}

// RotationPhase is a step of a password rotation (SPEC §8.9.2).
// +kubebuilder:validation:Enum=Applying;DualPassword;Finalizing
type RotationPhase string

// Rotation phases.
const (
	// RotationApplying makes the new password valid on the running engine.
	RotationApplying RotationPhase = "Applying"
	// RotationDualPassword is the grace period in which both passwords work.
	RotationDualPassword RotationPhase = "DualPassword"
	// RotationFinalizing replaces the pods, which ends the previous password.
	RotationFinalizing RotationPhase = "Finalizing"
)

// RotationStatus describes a rotation in progress.
type RotationStatus struct {
	Phase RotationPhase `json:"phase"`
	// FinalizeAfter is when the grace period ends.
	// +optional
	FinalizeAfter *metav1.Time `json:"finalizeAfter,omitempty"`
	// +optional
	Message string `json:"message,omitempty"`
}

// KeyVaultStatus records a publication to Azure Key Vault. If the vault or the
// name in the spec differs from it, the password is published again.
type KeyVaultStatus struct {
	VaultURL              string `json:"vaultUrl"`
	SecretName            string `json:"secretName"`
	SyncedPasswordVersion int64  `json:"syncedPasswordVersion"`
	// SecretVersion is Key Vault's own identifier of the published version.
	// +optional
	SecretVersion string      `json:"secretVersion,omitempty"`
	SyncedAt      metav1.Time `json:"syncedAt"`
}

// InstanceCredential is the password of one Redis or Dragonfly instance.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=icred
// +kubebuilder:printcolumn:name="Engine",type=string,JSONPath=`.spec.engine`
// +kubebuilder:printcolumn:name="Instance",type=string,JSONPath=`.spec.instanceName`
// +kubebuilder:printcolumn:name="Version",type=integer,JSONPath=`.status.passwordVersion`
// +kubebuilder:printcolumn:name="Accepted",type=integer,JSONPath=`.status.acceptedVersion`
// +kubebuilder:printcolumn:name="KeyVault",type=string,JSONPath=`.status.conditions[?(@.type=="KeyVaultSynced")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type InstanceCredential struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	Spec InstanceCredentialSpec `json:"spec"`
	// +optional
	Status InstanceCredentialStatus `json:"status,omitzero"`
}

// InstanceCredentialList is a list of InstanceCredentials.
//
// +kubebuilder:object:root=true
type InstanceCredentialList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []InstanceCredential `json:"items"`
}

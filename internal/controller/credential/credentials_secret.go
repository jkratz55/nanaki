package credential

import (
	"strconv"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

// firstPasswordVersion is the version of the password an instance starts with.
const firstPasswordVersion = 1

// refusal says why a Secret cannot be used. The reason and message are shown as
// the condition SecretReady.
type refusal struct {
	reason  string
	message string
}

func (r *refusal) Error() string { return r.message }

// newSecret builds the Secret of a credential that never had one.
func newSecret(credential *v1alpha1.InstanceCredential, password secret.Value) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:       credential.Namespace,
			Name:            naming.CredentialsSecret(credential.Name),
			Labels:          naming.ObjectLabels(credential.Spec.InstanceName, credential.Spec.Engine),
			Annotations:     map[string]string{naming.AnnotationPasswordVersion: strconv.Itoa(firstPasswordVersion)},
			OwnerReferences: []metav1.OwnerReference{ownerReference(credential)},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{v1alpha1.SecretKeyPassword: []byte(password.Reveal())},
	}
}

// passwords are what a Secret holds. The previous and the next one are empty
// unless a rotation is in progress.
type passwords struct {
	current, previous, next secret.Value
}

func passwordsOf(existing *corev1.Secret) passwords {
	return passwords{
		current:  secret.New(string(existing.Data[v1alpha1.SecretKeyPassword])),
		previous: secret.New(string(existing.Data[v1alpha1.SecretKeyPreviousPassword])),
		next:     secret.New(string(existing.Data[v1alpha1.SecretKeyNextPassword])),
	}
}

// storeNext adds a password that nothing uses yet, and the request it answers.
// Since both are written at once, a request never produces two passwords.
func storeNext(existing *corev1.Secret, next secret.Value, request string) {
	existing.Data[v1alpha1.SecretKeyNextPassword] = []byte(next.Reveal())
	metav1.SetMetaDataAnnotation(&existing.ObjectMeta, naming.AnnotationRotationRequest, request)
}

// promoteNext makes the next password the current one. Pods that start from now
// on use it.
func promoteNext(existing *corev1.Secret) {
	existing.Data[v1alpha1.SecretKeyPreviousPassword] = existing.Data[v1alpha1.SecretKeyPassword]
	existing.Data[v1alpha1.SecretKeyPassword] = existing.Data[v1alpha1.SecretKeyNextPassword]
	delete(existing.Data, v1alpha1.SecretKeyNextPassword)
	version := strconv.FormatInt(passwordVersion(existing)+1, 10)
	metav1.SetMetaDataAnnotation(&existing.ObjectMeta, naming.AnnotationPasswordVersion, version)
}

func ownerReference(credential *v1alpha1.InstanceCredential) metav1.OwnerReference {
	return *metav1.NewControllerRef(credential, v1alpha1.GroupVersion.WithKind("InstanceCredential"))
}

// checkSecret returns a refusal unless existing belongs to credential and holds a
// password. A Secret nobody controls belongs to the credential if its labels say
// so; that is how an administrator can put a lost password back.
func checkSecret(existing *corev1.Secret, credential *v1alpha1.InstanceCredential) error {
	owner := metav1.GetControllerOf(existing)
	belongs := existing.Labels[naming.LabelManagedBy] == naming.ManagedByNanaki &&
		existing.Labels[naming.LabelInstance] == credential.Spec.InstanceName
	if owner != nil {
		belongs = owner.UID == credential.UID
	}
	if !belongs {
		return &refusal{"SecretOwnedByOther", "Secret " + existing.Name + " exists and belongs to something else"}
	}
	if len(existing.Data[v1alpha1.SecretKeyPassword]) == 0 {
		return &refusal{"SecretCorrupt", "Secret " + existing.Name + " has no password. The running instance still uses " +
			"the lost one, so no new password was generated; put the old one back"}
	}
	return nil
}

// repairMetadata restores the labels, owner reference and version of a Secret and
// reports whether anything was missing. It never touches the passwords.
//
// A version that is lower than one seen before comes from a backup. Versions must never go
// back: the next rotation would get a number that pods already have and that counts as
// finalized, so that it would end at once, with the old password still valid.
func repairMetadata(existing *corev1.Secret, credential *v1alpha1.InstanceCredential) (changed bool) {
	for key, value := range naming.ObjectLabels(credential.Spec.InstanceName, credential.Spec.Engine) {
		if existing.Labels[key] != value {
			metav1.SetMetaDataLabel(&existing.ObjectMeta, key, value)
			changed = true
		}
	}
	if metav1.GetControllerOf(existing) == nil {
		existing.OwnerReferences = append(existing.OwnerReferences, ownerReference(credential))
		changed = true
	}
	if version := passwordVersion(existing); version == 0 || version < credential.Status.PasswordVersion {
		metav1.SetMetaDataAnnotation(&existing.ObjectMeta, naming.AnnotationPasswordVersion,
			strconv.FormatInt(restoredVersion(credential.Status), 10))
		if observed := credential.Status.ObservedRotationRequest; observed != "" {
			// The request in a backup is an older one, so the last one would be taken for new.
			metav1.SetMetaDataAnnotation(&existing.ObjectMeta, naming.AnnotationRotationRequest, observed)
		}
		changed = true
	}
	return changed
}

// restoredVersion returns the version for a Secret that was put back. In the middle of a
// rotation nobody can tell which of the passwords it has, and which the servers and HAProxy
// use. As a new version it is brought into use everywhere, like any other password.
func restoredVersion(status v1alpha1.InstanceCredentialStatus) int64 {
	version := max(status.PasswordVersion, firstPasswordVersion)
	if status.Rotation != nil {
		version++
	}
	return version
}

// passwordVersion returns the version a Secret is annotated with, or 0 if the
// annotation is missing or damaged.
func passwordVersion(existing *corev1.Secret) int64 {
	version, err := strconv.ParseInt(existing.Annotations[naming.AnnotationPasswordVersion], 10, 64)
	if err != nil || version < firstPasswordVersion {
		return 0
	}
	return version
}

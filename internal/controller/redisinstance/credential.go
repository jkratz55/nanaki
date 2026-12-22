package redisinstance

import (
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

// credentialOf builds the InstanceCredential of an instance.
func credentialOf(instance *v1alpha1.RedisInstance) *v1alpha1.InstanceCredential {
	engine := string(instancespec.EngineRedis)
	return &v1alpha1.InstanceCredential{
		TypeMeta: metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: "InstanceCredential"},
		ObjectMeta: metav1.ObjectMeta{
			Namespace: instance.Namespace,
			Name:      instance.Name,
			Labels:    naming.ObjectLabels(instance.Name, engine),
			OwnerReferences: []metav1.OwnerReference{
				*metav1.NewControllerRef(instance, v1alpha1.GroupVersion.WithKind("RedisInstance")),
			},
		},
		Spec: v1alpha1.InstanceCredentialSpec{
			Engine: engine, InstanceName: instance.Name, KeyVault: instance.Spec.Credentials.KeyVault,
		},
	}
}

// reportCredential sets the condition CredentialsReady and returns whether the
// password can be used.
func reportCredential(instance *v1alpha1.RedisInstance, credential *v1alpha1.InstanceCredential) bool {
	secretReady := meta.FindStatusCondition(credential.Status.Conditions, v1alpha1.ConditionSecretReady)
	switch {
	case secretReady != nil && secretReady.Status == metav1.ConditionFalse:
		setCondition(instance, v1alpha1.ConditionCredentialsReady, metav1.ConditionFalse, secretReady.Reason, secretReady.Message)
		return false
	case secretReady == nil || credential.Status.AcceptedVersion == 0 || credential.Status.FinalizedVersion == 0:
		setCondition(instance, v1alpha1.ConditionCredentialsReady, metav1.ConditionFalse, "Pending", "the password has not been generated yet")
		return false
	}
	message := ""
	if rotation := credential.Status.Rotation; rotation != nil {
		message = "RotationInProgress: " + string(rotation.Phase)
	}
	instance.Status.CredentialsSecretName = naming.CredentialsSecret(instance.Name)
	setCondition(instance, v1alpha1.ConditionCredentialsReady, metav1.ConditionTrue, "Available", message)
	return true
}

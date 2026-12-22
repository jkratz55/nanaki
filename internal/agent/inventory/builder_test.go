package inventory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
)

// fakeDetails knows one certificate and says the same group for every release.
type fakeDetails struct{}

func (fakeDetails) certificate(secret types.NamespacedName) certificateDetails {
	return certificateDetails{caPEM: "CA of " + secret.String(), notAfter: &metav1.Time{Time: now}}
}

func (fakeDetails) masterGroup(release types.NamespacedName) string {
	return "group of " + release.String()
}

func newSurroundings() surroundings {
	return surroundings{objects: newObjects(), details: fakeDetails{}, clusterDomain: "cluster.local", now: now}
}

func TestNewInstance(t *testing.T) {
	instance := newInstance(agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, "a", &metav1.ObjectMeta{
		Namespace: "ns", Name: "ignored", UID: "u", Generation: 7, CreationTimestamp: metav1.Time{Time: now},
		Labels:      map[string]string{"nanaki.jkratz55.github.io/team": "t", "nanaki.jkratz55.github.io.evil": "x", "app": "y"},
		Annotations: map[string]string{"nanaki.jkratz55.github.io/change-id": "c", "kubectl.kubernetes.io/last-applied-configuration": "{}"},
	})
	ref := instance.GetRef()
	assert.Equal(t, []string{"ns", "a", "u"}, []string{ref.GetNamespace(), ref.GetName(), ref.GetUid()})
	assert.Equal(t, agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, ref.GetKind())
	assert.Equal(t, now, instance.GetCreatedAt().AsTime())
	assert.Equal(t, int64(7), instance.GetGeneration())
	assert.Equal(t, map[string]string{"nanaki.jkratz55.github.io/team": "t"}, instance.GetLabels())
	assert.Equal(t, map[string]string{"nanaki.jkratz55.github.io/change-id": "c"}, instance.GetAnnotations())
}

func TestSurroundings_IsStarting(t *testing.T) {
	around := newSurroundings()
	ref := &agentpb.InstanceRef{Name: "a", Uid: "u"}
	created := func(age time.Duration) *metav1.ObjectMeta {
		return &metav1.ObjectMeta{CreationTimestamp: metav1.Time{Time: now.Add(-age)}}
	}
	assert.True(t, around.isStarting(ref, created(startupTime-1)))
	assert.False(t, around.isStarting(ref, created(startupTime)))
	around.settled = map[instanceKey]string{keyOf(ref): "another"}
	assert.True(t, around.isStarting(ref, created(0)))
	around.settled[keyOf(ref)] = "u"
	assert.False(t, around.isStarting(ref, created(0)))
}

func TestNewConditions(t *testing.T) {
	converted := newConditions([]metav1.Condition{
		{Type: "Ready", Status: "False", Reason: "R", Message: "M", LastTransitionTime: metav1.Time{Time: now}}, {Type: "Other"},
	})
	assert.Equal(t, []string{"Ready", "False", "R", "M"},
		[]string{converted[0].GetType(), converted[0].GetStatus(), converted[0].GetReason(), converted[0].GetMessage()})
	assert.Equal(t, now, converted[0].GetLastTransitionTime().AsTime())
	assert.Nil(t, converted[1].GetLastTransitionTime())
}

func TestDescribeCredential(t *testing.T) {
	info := &agentpb.CredentialsInfo{}
	describeCredential(info, nil)
	assert.False(t, info.GetKeyVaultConfigured())
	credential := &v1alpha1.InstanceCredential{Status: v1alpha1.InstanceCredentialStatus{
		PasswordVersion: 3, AcceptedVersion: 2, FinalizedVersion: 1, LastRotatedAt: &metav1.Time{Time: now},
		Rotation:   &v1alpha1.RotationStatus{Phase: "Overlap", FinalizeAfter: &metav1.Time{Time: now.Add(time.Hour)}},
		Conditions: []metav1.Condition{{Type: "Ready", Status: "True"}, {Type: v1alpha1.ConditionKeyVaultSynced, Status: "False", Message: "denied"}},
	}}
	describeCredential(info, credential)
	assert.Equal(t, []int64{3, 2, 1}, []int64{info.GetPasswordVersion(), info.GetAcceptedVersion(), info.GetFinalizedVersion()})
	assert.Equal(t, "Overlap", info.GetRotationPhase())
	assert.Equal(t, now, info.GetLastRotatedAt().AsTime())
	assert.Equal(t, now.Add(time.Hour), info.GetRotationFinalizeAfter().AsTime())
	assert.False(t, info.GetKeyVaultConfigured())
	assert.Empty(t, info.GetKeyVaultMessage())

	credential.Spec.KeyVault = &v1alpha1.KeyVaultSpec{SecretName: "nanaki-a"}
	describeCredential(info, credential)
	assert.True(t, info.GetKeyVaultConfigured())
	assert.Equal(t, "nanaki-a", info.GetKeyVaultSecretName())
	assert.False(t, info.GetKeyVaultSynced())
	assert.Equal(t, "denied", info.GetKeyVaultMessage())
	credential.Status.Conditions[1].Status = metav1.ConditionTrue
	info = &agentpb.CredentialsInfo{}
	describeCredential(info, credential)
	assert.True(t, info.GetKeyVaultSynced())
	assert.Empty(t, info.GetKeyVaultMessage())
}

func TestImageTag(t *testing.T) {
	for image, want := range map[string]string{
		"redis:8.2.1": "8.2.1", "example.com:5000/x/redis:8@sha256:abc": "8", "example.com:5000/redis": "", "redis@sha256:abc": "", "": "",
	} {
		assert.Equal(t, want, imageTag(image), image)
	}
}

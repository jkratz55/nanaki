package inventory

import (
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
)

// startupTime is how long an instance may take to get ready before that counts as a
// fault. Neither the chart nor the Dragonfly operator says whether it ever was ready, and
// the Agent only knows if it was running then.
const startupTime = 10 * time.Minute

// surroundings is what the builders know besides the object that an instance stands for.
type surroundings struct {
	*objects
	details       detailSource
	roles         map[instanceKey]access.Roles
	settled       map[instanceKey]string // the UIDs of the instances that have been ready
	clusterDomain string
	now           time.Time
}

// isStarting reports whether an instance may still be on its way to becoming ready. object
// is the one that stands for it.
func (s surroundings) isStarting(ref *agentpb.InstanceRef, object metav1.Object) bool {
	return s.now.Sub(object.GetCreationTimestamp().Time) < startupTime && s.settled[keyOf(ref)] != ref.GetUid()
}

// detailSource knows what is neither in the caches nor may be there.
type detailSource interface {
	// certificate returns what is known about the certificate in a Secret.
	certificate(secret types.NamespacedName) certificateDetails
	// masterGroup returns what a redis-ha release calls its group in Sentinel.
	masterGroup(release types.NamespacedName) string
}

// certificateDetails is what clients need to know about an instance's certificate. Both
// are empty if they are not known.
type certificateDetails struct {
	caPEM    string
	notAfter *metav1.Time
}

// newInstance returns a message with what is common to all kinds. object is the primary
// one, which stands for the instance.
func newInstance(kind agentpb.ResourceKind, name string, object metav1.Object) *agentpb.Instance {
	return &agentpb.Instance{
		Ref: &agentpb.InstanceRef{
			Kind: kind, Namespace: object.GetNamespace(), Name: name, Uid: string(object.GetUID()),
		},
		CreatedAt:   timestamppb.New(object.GetCreationTimestamp().Time),
		Labels:      ownKeys(object.GetLabels()),
		Annotations: ownKeys(object.GetAnnotations()),
		Generation:  object.GetGeneration(),
	}
}

// ownKeys returns the labels or annotations that are Nanaki's. Others are nobody's
// business outside the cluster.
func ownKeys(all map[string]string) map[string]string {
	own := map[string]string{}
	for key, value := range all {
		if strings.HasPrefix(key, naming.Domain+"/") {
			own[key] = value
		}
	}
	return own
}

func newConditions(conditions []metav1.Condition) []*agentpb.Condition {
	converted := make([]*agentpb.Condition, len(conditions))
	for i, condition := range conditions {
		converted[i] = &agentpb.Condition{
			Type: condition.Type, Status: string(condition.Status), Reason: condition.Reason, Message: condition.Message,
			LastTransitionTime: timestamp(&condition.LastTransitionTime),
		}
	}
	return converted
}

// describeCredential fills in what an InstanceCredential says about the password.
func describeCredential(info *agentpb.CredentialsInfo, credential *v1alpha1.InstanceCredential) {
	if credential == nil {
		return
	}
	status := credential.Status
	info.PasswordVersion, info.AcceptedVersion, info.FinalizedVersion = status.PasswordVersion, status.AcceptedVersion, status.FinalizedVersion
	info.LastRotatedAt = timestamp(status.LastRotatedAt)
	if rotation := status.Rotation; rotation != nil {
		info.RotationPhase, info.RotationFinalizeAfter = string(rotation.Phase), timestamp(rotation.FinalizeAfter)
	}
	vault := credential.Spec.KeyVault
	if vault == nil {
		return
	}
	info.KeyVaultConfigured, info.KeyVaultSecretName = true, vault.SecretName
	for _, condition := range status.Conditions {
		if condition.Type != v1alpha1.ConditionKeyVaultSynced {
			continue
		}
		info.KeyVaultSynced = condition.Status == metav1.ConditionTrue
		if !info.KeyVaultSynced {
			info.KeyVaultMessage = condition.Message
		}
	}
}

// imageTag returns the tag of an image, or "" if it has none. A colon before the last
// slash belongs to the port of the registry.
func imageTag(image string) string {
	image, _, _ = strings.Cut(image, "@")
	image = image[strings.LastIndex(image, "/")+1:]
	_, tag, _ := strings.Cut(image, ":")
	return tag
}

// milliCPU and memory return 0 if nothing is specified.
func milliCPU(resources corev1.ResourceList) int64 { return resources.Cpu().MilliValue() }
func memory(resources corev1.ResourceList) int64   { return resources.Memory().Value() }

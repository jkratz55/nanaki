package foreignapi

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// DragonflyGVK identifies the Dragonfly operator's only resource.
var DragonflyGVK = schema.GroupVersionKind{Group: "dragonflydb.io", Version: "v1alpha1", Kind: "Dragonfly"}

// Values of DragonflyStatus.Phase.
const (
	DragonflyPhaseResourcesCreated = "ResourcesCreated"
	DragonflyPhaseConfiguring      = "Configuring"
	DragonflyPhaseReady            = "Ready"
	DragonflyPhaseReadyLegacy      = "ready" // written by older operators
	DragonflyPhaseRollingUpdate    = "RollingUpdate"
	DragonflyPhaseNotReady         = "NotReady"
)

// Dragonfly is one Dragonfly deployment.
type Dragonfly struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	Spec   DragonflySpec   `json:"spec"`
	Status DragonflyStatus `json:"status,omitzero"`
}

// DragonflySpec is the part of the desired state that Nanaki uses.
type DragonflySpec struct {
	Image                                string                                                  `json:"image,omitempty"`
	Replicas                             int32                                                   `json:"replicas"` // total pods, including the master
	Resources                            *corev1.ResourceRequirements                            `json:"resources,omitempty"`
	Args                                 []string                                                `json:"args,omitempty"`
	PodMetadata                          *ObjectMetadata                                         `json:"podMetadata,omitempty"`
	OwnedObjectsMetadata                 *ObjectMetadata                                         `json:"ownedObjectsMetadata,omitempty"`
	Authentication                       *DragonflyAuthentication                                `json:"authentication,omitempty"`
	TLSSecretRef                         *corev1.SecretReference                                 `json:"tlsSecretRef,omitempty"`
	ServiceSpec                          *DragonflyServiceSpec                                   `json:"serviceSpec,omitempty"`
	Snapshot                             *DragonflySnapshot                                      `json:"snapshot,omitempty"`
	Tiering                              *DragonflyTiering                                       `json:"tiering,omitempty"`
	PersistentVolumeClaimRetentionPolicy *appsv1.StatefulSetPersistentVolumeClaimRetentionPolicy `json:"persistentVolumeClaimRetentionPolicy,omitempty"`
	TerminationGracePeriodSeconds        *int64                                                  `json:"terminationGracePeriodSeconds,omitempty"`
	TopologySpreadConstraints            []corev1.TopologySpreadConstraint                       `json:"topologySpreadConstraints,omitempty"`
	NodeSelector                         map[string]string                                       `json:"nodeSelector,omitempty"`
	Tolerations                          []corev1.Toleration                                     `json:"tolerations,omitempty"`
}

// ObjectMetadata holds labels and annotations the operator adds to objects.
type ObjectMetadata struct {
	Annotations map[string]string `json:"annotations,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
}

// DragonflyAuthentication says where the password comes from.
type DragonflyAuthentication struct {
	PasswordFromSecret *corev1.SecretKeySelector `json:"passwordFromSecret,omitempty"`
}

// DragonflyServiceSpec customises the Service clients connect to.
type DragonflyServiceSpec struct {
	Name string `json:"name,omitempty"` // defaults to the resource's name
}

// DragonflySnapshot configures snapshots. The volume cannot change later.
type DragonflySnapshot struct {
	Cron                      string                            `json:"cron,omitempty"`
	PersistentVolumeClaimSpec *corev1.PersistentVolumeClaimSpec `json:"persistentVolumeClaimSpec,omitempty"`
}

// DragonflyTiering configures SSD tiering. The volume cannot change later.
type DragonflyTiering struct {
	PersistentVolumeClaimSpec *corev1.PersistentVolumeClaimSpec `json:"persistentVolumeClaimSpec,omitempty"`
}

// DragonflyStatus is all the operator reports about an instance.
type DragonflyStatus struct {
	Phase string `json:"phase,omitempty"`
}

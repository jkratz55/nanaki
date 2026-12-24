package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RedisInstancePhase is a one-word summary of a RedisInstance's conditions.
// +kubebuilder:validation:Enum=Pending;Provisioning;Ready;Updating;Degraded;Failed;Terminating
type RedisInstancePhase string

// Phases of a RedisInstance (SPEC §8.13).
const (
	PhasePending      RedisInstancePhase = "Pending"
	PhaseProvisioning RedisInstancePhase = "Provisioning"
	PhaseReady        RedisInstancePhase = "Ready"
	PhaseUpdating     RedisInstancePhase = "Updating"
	PhaseDegraded     RedisInstancePhase = "Degraded"
	PhaseFailed       RedisInstancePhase = "Failed"
	PhaseTerminating  RedisInstancePhase = "Terminating"
)

// Condition types of a RedisInstance (SPEC §8.13).
const (
	ConditionReconciled       = "Reconciled"
	ConditionCredentialsReady = "CredentialsReady"
	ConditionCertificateReady = "CertificateReady"
	ConditionVolumesReady     = "VolumesReady"
	ConditionRolloutComplete  = "RolloutComplete"
	ConditionAvailable        = "Available"
	ConditionReady            = "Ready" // also used by InstanceCredential
)

// RedisInstanceSpec is the desired state of one Redis Sentinel deployment. Every
// cluster-specific value (image, storage class, issuer) is explicit, so that the
// manifest in Git fully describes what will run.
type RedisInstanceSpec struct {
	// Image is the full Redis image reference in repository:tag form. Digests are
	// not supported, because the embedded chart composes the image from the two
	// parts. The tag is what follows the last colon and cannot contain "/", so a
	// registry port ("localhost:5000/redis") is never mistaken for a tag.
	// +kubebuilder:validation:Pattern=`^[^@\s]+:[^@:/\s]+$`
	Image string `json:"image"`

	// Version is the Redis version the image provides, for display only.
	// +kubebuilder:validation:MinLength=1
	Version string `json:"version"`

	// Replicas is the total number of Redis pods: one master, the rest replicas.
	// Each also runs a Sentinel, so the number is odd to allow a clear majority.
	// +kubebuilder:validation:Minimum=3
	// +kubebuilder:validation:Maximum=7
	// +kubebuilder:validation:XValidation:rule="self % 2 == 1",message="replicas must be odd"
	Replicas int32 `json:"replicas"`

	// Resources of the redis container. A memory limit is required, because
	// maxmemory is derived from it.
	// +kubebuilder:validation:XValidation:rule="has(self.limits) && 'memory' in self.limits",message="a memory limit is required"
	// +kubebuilder:validation:XValidation:rule="!has(self.limits) || !('memory' in self.limits) || quantity(string(self.limits['memory'])).isGreaterThan(quantity('0'))",message="the memory limit must be positive"
	// +kubebuilder:validation:XValidation:rule="!has(self.requests) || !('memory' in self.requests) || !has(self.limits) || !('memory' in self.limits) || quantity(string(self.requests['memory'])).compareTo(quantity(string(self.limits['memory']))) <= 0",message="the memory request cannot exceed the memory limit"
	Resources corev1.ResourceRequirements `json:"resources"`

	// MaxMemoryPercent is the share of the memory limit given to Redis as
	// maxmemory. The rest is headroom for copy-on-write and buffers.
	// +kubebuilder:default=75
	// +kubebuilder:validation:Minimum=10
	// +kubebuilder:validation:Maximum=95
	// +optional
	MaxMemoryPercent int32 `json:"maxMemoryPercent,omitempty"`

	// Config holds additional redis.conf settings. Each entry becomes one line of
	// the file and must not be able to start another. Settings Nanaki manages
	// itself are refused by the Controller (SPEC §6.8).
	// +kubebuilder:validation:MaxProperties=32
	// +kubebuilder:validation:XValidation:rule="self.all(key, key.matches('^[a-z][a-z0-9-]{0,63}$'))",message="config keys must be lower-case letters, digits and dashes"
	// +optional
	Config map[string]ConfigValue `json:"config,omitempty"`

	// Persistence configures the data volume every pod has.
	Persistence PersistenceSpec `json:"persistence"`

	// TLS turns on TLS on the ports clients connect to.
	// +optional
	TLS *TLSSpec `json:"tls,omitempty"`

	// Proxy configures the HAProxy pods in front of the instance.
	// +optional
	Proxy ProxySpec `json:"proxy,omitzero"`

	// Credentials configures where the generated password is published.
	// +optional
	Credentials CredentialsSpec `json:"credentials,omitzero"`

	// NetworkPolicy restricts direct access to the Redis and Sentinel ports.
	// +optional
	NetworkPolicy *NetworkPolicySpec `json:"networkPolicy,omitempty"`

	// Scheduling constrains the nodes the pods run on.
	// +optional
	Scheduling *SchedulingSpec `json:"scheduling,omitempty"`

	// Paused stops the Controller from changing anything about this instance. It
	// is meant for incident response only.
	// +optional
	Paused bool `json:"paused,omitempty"`
}

// ConfigValue is the value of one redis.conf setting: a single line without control
// characters, some of which YAML takes for line breaks. It is a type of its own because the API server can only limit the values of a map through
// their type; the same check written as a CEL rule over the map exceeds the cost
// the API server allows.
// +kubebuilder:validation:MaxLength=256
// +kubebuilder:validation:Pattern=`^[^\x00-\x1f\x7f-\x9f\x{2028}\x{2029}]*$`
type ConfigValue string

// PersistenceSpec describes the data volume of each Redis pod.
type PersistenceSpec struct {
	// Size of the volume. It can grow but never shrink.
	// +kubebuilder:validation:XValidation:rule="quantity(string(self)).compareTo(quantity(string(oldSelf))) >= 0",message="size cannot be reduced"
	Size resource.Quantity `json:"size"`

	// StorageClassName of the volume. Immutable.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="storageClassName is immutable"
	StorageClassName string `json:"storageClassName"`
}

// TLSSpec describes the server certificate of an instance.
type TLSSpec struct {
	// IssuerRef names the cert-manager issuer that signs the certificate.
	IssuerRef IssuerReference `json:"issuerRef"`

	// Duration of the certificate. Defaults to 8760h.
	// +optional
	Duration *metav1.Duration `json:"duration,omitempty"`

	// RenewBefore is how long before expiry the certificate is renewed. Defaults
	// to 720h.
	// +optional
	RenewBefore *metav1.Duration `json:"renewBefore,omitempty"`
}

// IssuerReference identifies a cert-manager issuer.
type IssuerReference struct {
	// +kubebuilder:default="cert-manager.io"
	// +optional
	Group string `json:"group,omitempty"`
	// +kubebuilder:validation:Enum=Issuer;ClusterIssuer
	Kind string `json:"kind"`
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// ProxySpec configures HAProxy.
type ProxySpec struct {
	// Replicas of HAProxy. Defaults to 3.
	// +kubebuilder:validation:Minimum=2
	// +optional
	Replicas *int32 `json:"replicas,omitempty"`

	// Resources of the haproxy container. Defaults to the Controller's
	// configuration.
	// +optional
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`
}

// CredentialsSpec configures the publication of the instance's password.
type CredentialsSpec struct {
	// KeyVault publishes the password to Azure Key Vault when set.
	// +optional
	KeyVault *KeyVaultSpec `json:"keyVault,omitempty"`
}

// NetworkPolicySpec decides who may bypass HAProxy.
type NetworkPolicySpec struct {
	Enabled bool `json:"enabled"`

	// MonitoringNamespaces may scrape metrics. Empty means nobody may.
	// +optional
	MonitoringNamespaces []string `json:"monitoringNamespaces,omitempty"`

	// MonitoringPodSelector narrows monitoring access to pods with these labels.
	// +optional
	MonitoringPodSelector map[string]string `json:"monitoringPodSelector,omitempty"`

	// AdminNamespaces may connect to Redis and Sentinel directly, in addition to
	// the Controller's own namespace.
	// +optional
	AdminNamespaces []string `json:"adminNamespaces,omitempty"`
}

// SchedulingSpec constrains the nodes pods run on.
type SchedulingSpec struct {
	// +optional
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`
	// +optional
	Tolerations []corev1.Toleration `json:"tolerations,omitempty"`
}

// RedisInstanceStatus is the observed state of a RedisInstance.
type RedisInstanceStatus struct {
	// ObservedGeneration is the generation last fully applied.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Phase summarises the conditions in one word.
	// +optional
	Phase RedisInstancePhase `json:"phase,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Replicas is the number of Redis pods that exist.
	// +optional
	Replicas int32 `json:"replicas,omitempty"`
	// ReadyReplicas is the number of Redis pods that are ready.
	// +optional
	ReadyReplicas int32 `json:"readyReplicas,omitempty"`
	// UpdatedReplicas is the number of Redis pods at the current revision.
	// +optional
	UpdatedReplicas int32 `json:"updatedReplicas,omitempty"`
	// ProxyReadyReplicas is the number of HAProxy pods that are ready.
	// +optional
	ProxyReadyReplicas int32 `json:"proxyReadyReplicas,omitempty"`

	// Master is the pod Sentinel reports as master.
	// +optional
	Master *MasterStatus `json:"master,omitempty"`

	// Endpoints are the addresses clients use.
	// +optional
	Endpoints *EndpointsStatus `json:"endpoints,omitempty"`

	// +optional
	CredentialsSecretName string `json:"credentialsSecretName,omitempty"`
	// +optional
	TLSSecretName string `json:"tlsSecretName,omitempty"`
	// ChartVersion is the version of the embedded chart last applied.
	// +optional
	ChartVersion string `json:"chartVersion,omitempty"`

	// Rollout describes the replacement of pods in progress, if any.
	// +optional
	Rollout *RolloutStatus `json:"rollout,omitempty"`

	// ObservedRestartRequest is the restart-requested-at annotation whose restart
	// has completed on every pod.
	// +optional
	ObservedRestartRequest string `json:"observedRestartRequest,omitempty"`

	// FirstReadyAt is set once and never cleared. It tells an instance that is
	// still being provisioned from one that has degraded.
	// +optional
	FirstReadyAt *metav1.Time `json:"firstReadyAt,omitempty"`

	// FirstAvailableAt is set once and never cleared, when clients could connect
	// for the first time. From then on the instance may hold data, also if it never
	// was completely ready.
	// +optional
	FirstAvailableAt *metav1.Time `json:"firstAvailableAt,omitempty"`

	// Inventory lists the objects of the last successful apply. An object that is
	// no longer rendered is found here and deleted.
	// +optional
	Inventory []InventoryEntry `json:"inventory,omitempty"`
}

// MasterStatus says which pod is the master.
type MasterStatus struct {
	Pod        string      `json:"pod"`
	ObservedAt metav1.Time `json:"observedAt"`
}

// EndpointsStatus holds the addresses of an instance.
type EndpointsStatus struct {
	PrimaryHost  string `json:"primaryHost"`
	PrimaryPort  int32  `json:"primaryPort"`
	ReadOnlyHost string `json:"readOnlyHost"`
	ReadOnlyPort int32  `json:"readOnlyPort"`
	TLS          bool   `json:"tls"`
}

// RolloutState says whether a rollout is advancing.
// +kubebuilder:validation:Enum=InProgress;Stalled
type RolloutState string

// Rollout states.
const (
	RolloutInProgress RolloutState = "InProgress"
	RolloutStalled    RolloutState = "Stalled"
)

// RolloutStatus describes the replacement of pods in progress.
type RolloutStatus struct {
	State          RolloutState `json:"state"`
	TargetRevision string       `json:"targetRevision"`
	// Step is what the rollout is doing, such as "ReplacingPod".
	Step string `json:"step"`
	// Pod is the pod the step concerns, if it concerns one.
	// +optional
	Pod string `json:"pod,omitempty"`
	// +optional
	Message string `json:"message,omitempty"`
	// StartedAt is when the rollout began, for display and metrics.
	StartedAt metav1.Time `json:"startedAt"`
	// StepStartedAt changes whenever Step or Pod does. All timeouts are measured
	// from it, never from StartedAt.
	StepStartedAt metav1.Time `json:"stepStartedAt"`
}

// InventoryEntry identifies one applied object in the instance's namespace.
type InventoryEntry struct {
	// +optional
	Group string `json:"group,omitempty"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
}

// RedisInstance is a managed Redis deployment: Redis with Sentinel, behind
// HAProxy, with one volume per pod.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=rdi
// +kubebuilder:printcolumn:name="Version",type=string,JSONPath=`.spec.version`
// +kubebuilder:printcolumn:name="Replicas",type=integer,JSONPath=`.spec.replicas`
// +kubebuilder:printcolumn:name="Ready",type=integer,JSONPath=`.status.readyReplicas`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Master",type=string,JSONPath=`.status.master.pod`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type RedisInstance struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	Spec RedisInstanceSpec `json:"spec"`
	// +optional
	Status RedisInstanceStatus `json:"status,omitzero"`
}

// MayHoldData reports whether a client may ever have written something, so that no pod may be
// deleted while nobody knows which one is the master.
func (i *RedisInstance) MayHoldData() bool {
	return i.Status.FirstAvailableAt != nil || i.Status.FirstReadyAt != nil
}

// RedisInstanceList is a list of RedisInstances.
//
// +kubebuilder:object:root=true
type RedisInstanceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []RedisInstance `json:"items"`
}

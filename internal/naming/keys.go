package naming

// Domain is the Kubernetes API group and the prefix of every label, annotation
// and finalizer Nanaki defines (D-17). It appears in every manifest in Git, so
// changing it is a migration. No other package spells it out.
const Domain = "nanaki.jkratz55.github.io"

// Labels.
const (
	// LabelManagedBy is the standard Kubernetes label naming the managing tool.
	LabelManagedBy = "app.kubernetes.io/managed-by"
	// LabelInstance holds the instance name, on the primary resource and
	// everything derived from it.
	LabelInstance = Domain + "/instance"
	// LabelEngine is "redis" or "dragonfly".
	LabelEngine = Domain + "/engine"
	// LabelComponent tells a Redis instance's server pods from its proxy pods.
	LabelComponent = Domain + "/component"
	// LabelTeam holds the owning team's slug. It is also on pods, for cost
	// allocation, so changing it restarts the instance.
	LabelTeam = Domain + "/team"
	// LabelCostCenter holds the cost center code; like LabelTeam, it is on pods.
	LabelCostCenter = Domain + "/cost-center"
	// LabelEnvironment holds the environment name, on the primary resource only.
	LabelEnvironment = Domain + "/environment"
)

// Values of LabelManagedBy and LabelComponent.
const (
	ManagedByNanaki = "nanaki"
	ComponentRedis  = "redis"
	ComponentProxy  = "proxy"
)

// ObjectLabels returns the labels of every object that belongs to an instance.
func ObjectLabels(instance, engine string) map[string]string {
	return map[string]string{
		LabelManagedBy: ManagedByNanaki,
		LabelInstance:  instance,
		LabelEngine:    engine,
	}
}

// Annotations the Portal writes to the primary resource in the fleet repo.
const (
	// AnnotationInstanceID is the Portal's UUID of the instance.
	AnnotationInstanceID = Domain + "/instance-id"
	// AnnotationChangeID is the UUID of the change request that produced this
	// revision. Its appearance in the cluster proves the change was applied.
	AnnotationChangeID = Domain + "/change-id"
	// AnnotationSpec carries the InstanceSpec as canonical JSON.
	AnnotationSpec = Domain + "/spec"
	// AnnotationRequestedBy is the e-mail of whoever requested the last change.
	AnnotationRequestedBy = Domain + "/requested-by"
)

// Annotations through which components ask each other for work and record that
// it was done. Timestamps are RFC 3339.
const (
	// AnnotationRestartRequestedAt on a RedisInstance asks the Controller for a
	// rolling restart. Written by the Agent.
	AnnotationRestartRequestedAt = Domain + "/restart-requested-at"
	// AnnotationRotateRequestedAt on an InstanceCredential asks the Controller
	// for a new password. Written by the Agent.
	AnnotationRotateRequestedAt = Domain + "/rotate-requested-at"
	// AnnotationRestartedAt on a pod template makes its pods be replaced.
	AnnotationRestartedAt = Domain + "/restarted-at"
	// AnnotationCredentialsVersion on a pod template is the password version
	// its pods were started with.
	AnnotationCredentialsVersion = Domain + "/credentials-version"
	// AnnotationVolumeResize on the Redis pod template restarts pods to finish a
	// volume expansion the storage driver cannot complete online.
	AnnotationVolumeResize = Domain + "/volume-resize"
	// AnnotationTLSCertHash on the HAProxy pod template is the SHA-256 of the
	// certificate it serves, so that a renewal replaces the proxies.
	AnnotationTLSCertHash = Domain + "/tls-cert-hash"
	// AnnotationHAProxyConfigHash on the HAProxy pod template is the SHA-256 of
	// the patched proxy configuration.
	AnnotationHAProxyConfigHash = Domain + "/haproxy-config-hash"
	// AnnotationTLSReloadedHash on a Dragonfly resource is the SHA-256 of the
	// certificate its pods last reloaded. Written by the Agent.
	AnnotationTLSReloadedHash = Domain + "/tls-reloaded-hash"
	// AnnotationPasswordVersion on a credentials Secret is the version of the
	// password it holds, and the source of truth for it (D-34).
	AnnotationPasswordVersion = Domain + "/password-version"
	// AnnotationRotationRequest on a credentials Secret is the
	// AnnotationRotateRequestedAt value that produced its newest password.
	AnnotationRotationRequest = Domain + "/rotation-request"
)

// Finalizers.
const (
	FinalizerRedisInstance      = Domain + "/redisinstance"
	FinalizerInstanceCredential = Domain + "/instancecredential"
)

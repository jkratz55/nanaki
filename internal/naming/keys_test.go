package naming

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Kubernetes rejects a resource with a malformed key, so a typing mistake here
// would only show up in a cluster.
func TestDomain_KeysAreValid(t *testing.T) {
	keys := []string{
		LabelManagedBy, LabelInstance, LabelEngine, LabelComponent, LabelTeam, LabelCostCenter, LabelEnvironment,
		AnnotationInstanceID, AnnotationChangeID, AnnotationSpec, AnnotationRequestedBy,
		AnnotationRestartRequestedAt, AnnotationRotateRequestedAt, AnnotationRestartedAt,
		AnnotationCredentialsVersion, AnnotationVolumeResize, AnnotationTLSCertHash, AnnotationHAProxyConfigHash,
		AnnotationTLSReloadedHash, AnnotationPasswordVersion, AnnotationRotationRequest,
		FinalizerRedisInstance, FinalizerInstanceCredential,
	}
	seen := make(map[string]bool)
	for _, key := range keys {
		assert.Empty(t, validation.IsQualifiedName(key), key)
		assert.False(t, seen[key], "%s is defined twice", key)
		seen[key] = true
	}
}

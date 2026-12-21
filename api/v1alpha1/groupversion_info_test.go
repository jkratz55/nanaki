package v1alpha1

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/jkratz55/nanaki/internal/naming"
)

func TestAddToScheme_RegistersEveryKind(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, AddToScheme(scheme))

	for _, kind := range []string{
		KindRedisInstance, KindRedisInstance + "List", KindInstanceCredential, KindInstanceCredential + "List",
	} {
		assert.True(t, scheme.Recognizes(GroupVersion.WithKind(kind)), kind)
	}
}

// The group is spelled out once more in doc.go, because the CRD generator reads
// it from a comment.
func TestGroupVersion_MatchesTheGeneratorMarker(t *testing.T) {
	source, err := os.ReadFile("doc.go")
	require.NoError(t, err)

	assert.Contains(t, string(source), "+groupName="+naming.Domain+"\n")
	assert.Equal(t, naming.Domain, GroupVersion.Group)
}

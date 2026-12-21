package naming

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/util/validation"
)

func TestValidateSlug(t *testing.T) {
	for _, slug := range []string{"a", "7", "payments", "prod-eastus2", strings.Repeat("a", 63)} {
		require.NoError(t, ValidateSlug(slug), slug)
		assert.Empty(t, validation.IsValidLabelValue(slug), slug)
	}
	for _, slug := range []string{"", "Payments", "pay_ments", "-a", "a-", "a/b", "a\n", strings.Repeat("a", 64)} {
		require.Error(t, ValidateSlug(slug), "%q", slug)
	}
}

func TestValidateCostCenterCode(t *testing.T) {
	for _, code := range []string{"4411", "CC-4411", "cc_44.11", strings.Repeat("A", 63)} {
		require.NoError(t, ValidateCostCenterCode(code), code)
		assert.Empty(t, validation.IsValidLabelValue(code), code)
	}
	for _, code := range []string{"", "CC 4411", ".CC", "CC-", "CC/4411", strings.Repeat("A", 64)} {
		require.Error(t, ValidateCostCenterCode(code), "%q", code)
	}
}

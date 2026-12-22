package problem

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

func TestError_Error(t *testing.T) {
	assert.EqualError(t, NotFound("team"), "This team does not exist.")
	assert.EqualError(t, NameTaken("team", "payments"), `There is already a team "payments".`)
	err := Invalid(
		instancespec.FieldError{Field: "name", Code: FieldRequired, Message: "must not be empty"},
		instancespec.FieldError{Field: "slug", Code: FieldInvalid, Message: "must be a slug"})
	assert.EqualError(t, err, "The request is invalid.\n  name: must not be empty\n  slug: must be a slug")
}

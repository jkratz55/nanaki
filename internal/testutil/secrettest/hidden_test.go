package secrettest

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/secret"
)

func TestAssertHidden(t *testing.T) {
	type holder struct{ Password secret.Value }
	AssertHidden(t, holder{secret.New("hunter2")}, "hunter2")
	AssertHidden(t, secret.New("hunter2"), "hunter2")

	pretended := new(testing.T)
	AssertHidden(pretended, struct{ password string }{"hunter2"}, "hunter2")
	assert.True(t, pretended.Failed())
}

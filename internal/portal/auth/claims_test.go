package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClaims_DisplayName(t *testing.T) {
	claims := Claims{Email: "ada@example.com"}
	assert.Equal(t, "ada@example.com", claims.displayName())
	claims.Username = "ada"
	assert.Equal(t, "ada", claims.displayName())
	claims.Name = "Ada Lovelace"
	assert.Equal(t, "Ada Lovelace", claims.displayName())
}

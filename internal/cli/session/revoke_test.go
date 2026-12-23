package session

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/settings"
	"github.com/jkratz55/nanaki/internal/secret"
)

func TestRevoke(t *testing.T) {
	assert.NoError(t, Revoke(t.Context(), http.DefaultClient, settings.Credentials{RefreshToken: secret.New("a")}), "it cannot be done")
	refusing := settings.Credentials{RefreshToken: secret.New("a"), RevocationURL: newRefusingProvider(t)}
	assert.ErrorContains(t, Revoke(t.Context(), http.DefaultClient, refusing), "400 Bad Request")
}

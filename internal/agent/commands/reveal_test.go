package commands

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/sealing"
	"github.com/jkratz55/nanaki/internal/secret"
)

func TestRevealer_Execute(t *testing.T) {
	keys, err := sealing.NewKeyPair()
	require.NoError(t, err)
	resolver := &fakeResolver{password: secret.New("hunter2"), version: 3}
	reveal := func(key []byte) (output, error) {
		return (&revealer{resolver: resolver}).execute(t.Context(), work{
			command: &agentpb.Command{Action: &agentpb.Command_Reveal{Reveal: &agentpb.RevealCredentialsCommand{RecipientPublicKey: key}}},
		})
	}
	got, err := reveal(keys.PublicKey())
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"passwordVersion": int64(3)}, got.content)
	opened, err := keys.Open(newResult(got, nil, false).GetSealed())
	require.NoError(t, err)
	assert.Equal(t, []any{"default", "hunter2", int64(3)}, []any{opened.Username, opened.Password.Reveal(), opened.PasswordVersion})

	_, err = reveal([]byte("too short"))
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, codeOf(t, err))
	resolver.err = access.ErrNoPassword
	_, err = reveal(keys.PublicKey())
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NO_CREDENTIALS, codeOf(t, err))
	resolver.err = errors.New("forbidden")
	_, err = reveal(keys.PublicKey())
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, codeOf(t, err))
}

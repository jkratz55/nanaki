package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewLogoutCommand(t *testing.T) {
	terminal, portal, provider := signIn(t)

	result := terminal.Run("logout")
	assert.Zero(t, result.Code)
	assert.Equal(t, "Signed out of "+portal.URL()+".\n", result.Err)
	assert.Len(t, provider.Revoked(), 1)
	assert.Contains(t, provider.Revoked()[0], "refresh-")

	result = terminal.Run("whoami")
	assert.Equal(t, 4, result.Code)
	assert.Equal(t, "Error: you are not signed in to "+portal.URL()+": run \"nanaki login\"\n", result.Err)
	assert.Contains(t, terminal.Run("logout").Err, "You were not signed in")
	assert.Contains(t, terminal.Run("context", "list").Out, portal.URL(), "the context stays")
	assert.Zero(t, terminal.Run("login").Code, "and is where the next login goes")
}

func TestNewLogoutCommand_WithoutAContext(t *testing.T) {
	assert.Equal(t, 4, clitest.NewTerminal(t).Run("logout").Code)
}

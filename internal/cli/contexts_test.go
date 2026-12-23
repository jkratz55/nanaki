package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewContextCommand(t *testing.T) {
	terminal, first, _ := signIn(t)
	second := clitest.NewPortal(t)
	clitest.NewProvider(t, second)
	other := clitest.Me()
	other.User.Email = "eve@example.com"
	second.Answer("GET /me", 200, other)
	require.Zero(t, terminal.Run("login", "--server", second.URL(), "--context", "test").Code)
	who := func(arguments ...string) string { return terminal.Run(append([]string{"whoami"}, arguments...)...).Out }

	// The latest login is the current context.
	assert.Contains(t, who(), "eve@example.com")
	list := terminal.Run("context", "list")
	assert.Regexp(t, `(?m)^\*\s+test\s+`+second.URL()+`\s+yes$`, list.Out)
	assert.Regexp(t, `(?m)^\s+127\.0\.0\.1:\d+\s+`+first.URL()+`\s+yes$`, list.Out)

	name := first.URL()[len("http://"):]
	require.Zero(t, terminal.Run("context", "use", name).Code)
	assert.Contains(t, who(), "dev@example.com")
	assert.Contains(t, who("--context", "test"), "eve@example.com")
	t.Setenv("NANAKI_CONTEXT", "test")
	assert.Contains(t, who(), "eve@example.com")
	assert.Contains(t, who("--context", name), "dev@example.com")
	assert.Equal(t, 2, terminal.Run("whoami", "--context", "prod").Code)
}

func TestNewContextCommand_NeverSendsATokenToAnotherServer(t *testing.T) {
	terminal, _, _ := signIn(t)
	other := clitest.NewPortal(t)
	t.Setenv("NANAKI_SERVER", other.URL())

	result := terminal.Run("whoami")
	assert.Equal(t, 4, result.Code)
	assert.Contains(t, result.Err, "you are not signed in to "+other.URL())
	assert.Empty(t, other.Requests("GET /me"))

	t.Setenv("NANAKI_TOKEN", clitest.Token)
	other.Answer("GET /me", 200, clitest.Me())
	assert.Zero(t, terminal.Run("whoami").Code)
}

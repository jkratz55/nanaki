package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

// signIn returns a terminal whose user has signed in at the provider.
func signIn(t *testing.T) (*clitest.Terminal, *clitest.Portal, *clitest.Provider) {
	t.Helper()
	portal := clitest.NewPortal(t)
	provider := clitest.NewProvider(t, portal)
	portal.Answer("GET /me", 200, clitest.Me())
	terminal := clitest.NewTerminal(t)
	result := terminal.Run("login", "--server", portal.URL()+"/")
	require.Zero(t, result.Code, result.Err)
	assert.Empty(t, result.Out)
	assert.Contains(t, result.Err, "/activate?code=ABCD-EFGH")
	assert.Contains(t, result.Err, "enter ABCD-EFGH")
	assert.Contains(t, result.Err, "Signed in to "+portal.URL()+" as dev@example.com.")
	return terminal, portal, provider
}

func TestNewLoginCommand_KeepsTheUserSignedIn(t *testing.T) {
	terminal, portal, provider := signIn(t)

	result := terminal.Run("whoami")
	assert.Zero(t, result.Code, result.Err)
	assert.Contains(t, result.Out, "dev@example.com")
	assert.Contains(t, result.Out, portal.URL())
	assert.Equal(t, 1, provider.Issued())

	directory := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "nanaki")
	for _, name := range []string{"config.yaml", "credentials.json"} {
		about, err := os.Stat(filepath.Join(directory, name))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), about.Mode().Perm(), name)
	}
	about, err := os.Stat(directory)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), about.Mode().Perm())
	entries, err := os.ReadDir(directory)
	require.NoError(t, err)
	assert.Len(t, entries, 3, "the two and what locks them, but no drafts")
}

func TestNewLoginCommand_RenewsTheToken(t *testing.T) {
	portal := clitest.NewPortal(t)
	provider := clitest.NewProvider(t, portal)
	provider.SetLifetime(10) // Too short to be used by another command.
	portal.Answer("GET /me", 200, clitest.Me())
	terminal := clitest.NewTerminal(t)
	require.Zero(t, terminal.Run("login", "--server", portal.URL()).Code)

	for issued := 2; issued <= 3; issued++ { // Each refresh token works only once.
		require.Zero(t, terminal.Run("whoami").Code)
		assert.Equal(t, issued, provider.Issued())
	}
	provider.EndSession()
	result := terminal.Run("whoami")
	assert.Equal(t, 4, result.Code)
	assert.Equal(t, "Session expired. Run \"nanaki login\".\n", result.Err)
}

func TestNewLoginCommand_SaysWhyItFailed(t *testing.T) {
	for decision, reason := range map[string]string{
		"access_denied": "the login was declined", "expired_token": "the code has expired",
	} {
		portal := clitest.NewPortal(t)
		clitest.NewProvider(t, portal).Decide(decision)
		terminal := clitest.NewTerminal(t)
		result := terminal.Run("login", "--server", portal.URL())
		assert.Equal(t, 4, result.Code)
		assert.Contains(t, result.Err, reason)
		assert.Equal(t, 4, terminal.Run("whoami").Code, "nothing is stored")
	}
}

func TestNewLoginCommand_StoresNothingThatThePortalRefuses(t *testing.T) {
	portal := clitest.NewPortal(t)
	clitest.NewProvider(t, portal)
	portal.Refuse("GET /me", 401, "unauthenticated", "The e-mail address belongs to somebody else.")
	terminal := clitest.NewTerminal(t)
	result := terminal.Run("login", "--server", portal.URL())
	assert.Equal(t, 4, result.Code)
	assert.Contains(t, result.Err, "The e-mail address belongs to somebody else.")
	assert.Contains(t, terminal.Run("context", "list").Err, "There are no contexts yet.")
}

func TestNewLoginCommand_NeedsAnAddressThatIsSafe(t *testing.T) {
	terminal := clitest.NewTerminal(t)
	for _, arguments := range [][]string{{"login"}, {"login", "--server", "http://nanaki.example.com"}} {
		assert.Equal(t, 2, terminal.Run(arguments...).Code, arguments)
	}
}

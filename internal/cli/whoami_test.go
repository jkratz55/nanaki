package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewWhoamiCommand(t *testing.T) {
	portal := clitest.NewPortal(t)
	portal.Answer("GET /me", 200, clitest.Me())
	result := clitest.NewSignedInTerminal(t, portal).Run("whoami")
	assert.Equal(t, "Name:    Devin Developer\nE-mail:  dev@example.com\nRole:    user\nPortal:  "+portal.URL()+
		"\n\nTeams\nTEAM      NAME      ROLE\npayments  Payments  owner\n", result.Out)
}

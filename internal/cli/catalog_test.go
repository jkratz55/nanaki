package cli_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewEnvironmentCommand(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	result := clitest.NewSignedInTerminal(t, portal).Run("env", "list")
	assert.Equal(t, ""+
		"ENVIRONMENT  CHANGES   TLS  ENGINE     MEMORY PER POD                   PODS  SHARDS\n"+
		"prod         approval  yes  redis      256Mi to 64Gi in steps of 256Mi  3, 5  -\n"+
		"prod         approval  yes  dragonfly  256Mi to 64Gi in steps of 256Mi  3, 5  1 to 16\n", result.Out)
}

func TestNewVersionCommand(t *testing.T) {
	portal := clitest.NewPortal(t)
	portal.Answer("GET /catalog/versions", 200, clitest.Page(
		apiclient.CatalogVersion{ID: uuid.New(), Engine: "redis", Version: "8.12.2", Status: "active", IsDefault: true},
		apiclient.CatalogVersion{ID: uuid.New(), Engine: "redis", Version: "8.2.1", Status: "deprecated", Notes: "Has a\nbug"},
	))
	result := clitest.NewSignedInTerminal(t, portal).Run("version", "list", "--engine", "redis")
	assert.Equal(t, ""+
		"ENGINE  VERSION  STATUS      DEFAULT  NOTES\n"+
		"redis   8.12.2   active      default  -\n"+
		"redis   8.2.1    deprecated  -        Has a bug\n", result.Out)
	assert.Equal(t, "engine=redis", portal.Only("GET /catalog/versions").Query.Encode())
}

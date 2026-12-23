package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewInstanceCredentialsCommand(t *testing.T) {
	const password = "a/b@c:d%\x1b"
	portal := portalWith(t, clitest.Redis())
	reveal := "POST " + instancePath + "/credentials/reveal"
	portal.Answer(reveal, 200, apiclient.RevealedCredentials{Username: "default", Password: password, PasswordVersion: 3})
	terminal := clitest.NewSignedInTerminal(t, portal)
	url := "rediss://default:a%2Fb%40c%3Ad%25%1B@orders-haproxy.redis.svc.cluster.local:6379"

	assert.Equal(t, password+"\n", terminal.Run("instance", "credentials", "orders", "--field", "password").Out)
	assert.Equal(t, "default\n", terminal.Run("instance", "credentials", "orders", "--field", "username").Out)
	assert.Equal(t, url+"\n", terminal.Run("instance", "credentials", "orders", "--field", "url").Out)
	assert.Equal(t, "Username:  default\nPassword:  a/b@c:d%\\x1b\nURL:       "+url+"\n", terminal.Run("instance", "credentials", "orders").Out)

	unmanaged := clitest.Redis()
	unmanaged.Connection.Primary = nil
	portal.Answer("GET "+instancePath, 200, unmanaged)
	before := len(portal.Requests(reveal))
	result := terminal.Run("instance", "credentials", "orders", "--field", "url")
	assert.Equal(t, 1, result.Code)
	assert.Contains(t, result.Err, "there is no URL")
	assert.Len(t, portal.Requests(reveal), before, "nothing is revealed for nothing")

	portal.Refuse(reveal, 422, "no_credentials", "The instance has no password.")
	assert.Equal(t, 1, terminal.Run("instance", "credentials", "orders").Code)
	portal.Refuse(reveal, 403, "forbidden", "You may not do this.")
	assert.Equal(t, 4, terminal.Run("instance", "credentials", "orders").Code)
}

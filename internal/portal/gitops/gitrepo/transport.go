package gitrepo

import (
	"net/http"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"github.com/jkratz55/nanaki/internal/secret"
)

// InstallTransport makes every Repo of this process use an HTTP client, which knows the
// certificate authorities to trust. go-git keeps its transports in a global variable, so
// call it once, before the first Repo is used. The client must have no timeout: a clone
// may take long, and every operation has a time limit anyway.
func InstallTransport(httpClient *http.Client) {
	for _, scheme := range []string{"http", "https"} {
		client.InstallProtocol(scheme, githttp.NewClient(httpClient))
	}
}

// BearerAuth signs in with an access token alone.
func BearerAuth(token secret.Value) transport.AuthMethod {
	return &githttp.TokenAuth{Token: token.Reveal()}
}

// BasicAuth signs in with a user name, and an access token as the password.
func BasicAuth(username string, token secret.Value) transport.AuthMethod {
	return &githttp.BasicAuth{Username: username, Password: token.Reveal()}
}

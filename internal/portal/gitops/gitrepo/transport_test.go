package gitrepo

import (
	"bytes"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/cgi" //nolint:gosec // The vulnerability was fixed long before Go 1.27.
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/outbound"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/gittest"
)

// serveGit serves a repository over HTTPS with Git's own server, to whoever sends the
// given Authorization header.
func serveGit(t *testing.T, remote *gittest.Repository, authorization *string) *httptest.Server {
	remote.Git("config", "http.receivepack", "true")
	backend := &cgi.Handler{
		Path: filepath.Join(remote.Git("--exec-path"), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + filepath.Dir(remote.Path), "GIT_HTTP_EXPORT_ALL=1"},
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != *authorization {
			w.Header().Set("WWW-Authenticate", "Basic")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(r.Body) // CGI needs to know the length.
		if err != nil {
			return
		}
		r.Body, r.ContentLength, r.TransferEncoding = io.NopCloser(bytes.NewReader(body)), int64(len(body)), nil
		r.Header.Set("Content-Length", strconv.Itoa(len(body)))
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestInstallTransport_HTTPS(t *testing.T) {
	remote := newRemote(t)
	var authorization string
	server := serveGit(t, remote, &authorization)
	url := server.URL + "/fleet.git"
	repo := newRepo(t, url)

	_, err := repo.Sync(t.Context())
	require.ErrorContains(t, err, "certificate", "nobody trusts the server's certificate yet")
	bundle := filepath.Join(t.TempDir(), "ca.pem")
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	require.NoError(t, os.WriteFile(bundle, certificate, 0o600))
	httpClient, err := outbound.NewClient(bundle, 0)
	require.NoError(t, err)
	InstallTransport(httpClient)

	token := secret.New("t0ken")
	for name, tt := range map[string]struct {
		auth transport.AuthMethod
		want string
	}{
		"bearer": {BearerAuth(token), "Bearer t0ken"},
		"basic":  {BasicAuth("svc-nanaki", token), "Basic c3ZjLW5hbmFraTp0MGtlbg=="},
	} {
		t.Run(name, func(t *testing.T) {
			authorization = tt.want
			repo := newRepo(t, url)
			repo.options.Auth = tt.auth
			head := mustSync(t, repo)
			commit, err := repo.PushBranch(t.Context(), edit(head, name, gitops.FileEdit{Path: redisFile}))
			require.NoError(t, err)
			assert.Equal(t, commit, remote.Head(name))
			require.NoError(t, repo.DeleteRemoteBranch(t.Context(), name))
			assert.Empty(t, remote.Head(name))

			authorization = "something else"
			_, err = repo.Sync(t.Context())
			require.ErrorIs(t, err, transport.ErrAuthenticationRequired)
			assert.NotContains(t, err.Error(), "t0ken")
			assert.NotNil(t, repo.clone, "the clone is fine")
		})
	}
}

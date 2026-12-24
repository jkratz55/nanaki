package stack

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/internal/cli/session"
	"github.com/jkratz55/nanaki/internal/cli/settings"
)

// Fixed by test/e2e/environment/portal.yaml and the Makefile.
const (
	webAddress  = "127.0.0.1:28088"
	hubAddress  = ":29090"                                    // The Agent connects from the cluster.
	databaseURL = "postgres://nanaki:nanaki@localhost:25432/" //nolint:gosec // It is only good for this.
	database    = "nanaki"

	portalConfig = "test/e2e/environment/portal.yaml"
)

// Stack is everything that runs.
type Stack struct {
	*Cluster
	*Fleet

	directory string // absolute; .e2e in the root of the repository
	web, hub  *relay
	devsync   *process
	portals   []*Portal
	started   int // Portals so far
}

// Start starts one Portal and devsync. directory is what "make e2e-up" has filled.
func Start(ctx context.Context, directory string) (*Stack, error) {
	s := &Stack{directory: directory, Fleet: &Fleet{path: filepath.Join(directory, "fleet.git")}}
	if err := os.MkdirAll(filepath.Join(directory, "logs"), 0o700); err != nil { //nolint:gosec // The Makefile says which.
		return nil, err
	}
	var err error
	if s.Cluster, err = connect(filepath.Dir(directory), filepath.Join(directory, "kubeconfig")); err != nil {
		return nil, err
	}
	if s.web, err = startRelay(webAddress); err != nil {
		return nil, err
	}
	if s.hub, err = startRelay(hubAddress); err != nil {
		return nil, err
	}
	s.devsync, err = startProcess(directory, "devsync", nil, s.program("devsync"),
		"--repository", s.path, "--kubeconfig", s.kubeconfig)
	if err != nil {
		return nil, err
	}
	_, err = s.StartPortal(ctx)
	return s, err
}

// Close stops everything that Start and the tests have started.
func (s *Stack) Close() {
	for _, portal := range s.portals {
		portal.Stop()
	}
	if s.devsync != nil {
		s.devsync.stop()
	}
	for _, relay := range []*relay{s.web, s.hub} {
		if relay != nil {
			relay.close()
		}
	}
}

// ReplaceDatabase deletes the Portal's database and creates an empty one. No Portal may run.
func (s *Stack) ReplaceDatabase(ctx context.Context) error {
	connection, err := pgx.Connect(ctx, databaseURL+"postgres?sslmode=disable")
	if err != nil {
		return err
	}
	defer func() { _ = connection.Close(ctx) }()
	for _, statement := range []string{"DROP DATABASE " + database + " WITH (FORCE)", "CREATE DATABASE " + database} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stack) program(name string) string { return filepath.Join(s.directory, "bin", name) }

// StartPortal starts another replica and waits until it is ready. Requests go to the oldest one
// that runs, and so does the Agent when it connects.
//
// The stand-in for Bitbucket reads its pull requests only when it starts. So while there are two
// replicas, there must be no changes.
func (s *Stack) StartPortal(ctx context.Context) (*Portal, error) {
	s.started++
	port := 28100 + 10*s.started
	address := func(offset int) string { return "127.0.0.1:" + strconv.Itoa(port+offset) }
	p := &Portal{stack: s, name: "portal-" + strconv.Itoa(s.started), http: address(0), grpc: address(1), ops: address(2)}
	var err error
	p.process, err = startProcess(s.directory, p.name, []string{
		"NANAKI_HTTP__ADDRESS=" + p.http, "NANAKI_GRPC__ADDRESS=" + p.grpc, "NANAKI_OPS__ADDRESS=" + p.ops,
		"NANAKI_GITOPS__WORKDIR=" + s.directory + "/" + p.name + "-git",
	}, s.program("portal"), "serve", "--config", portalConfig)
	if err != nil {
		return nil, err
	}
	s.portals = append(s.portals, p)
	if err := p.awaitReady(ctx); err != nil {
		return nil, err
	}
	s.web.add(p.http)
	s.hub.add(p.grpc)
	return p, nil
}

// OldestPortal returns the replica to which requests go.
func (s *Stack) OldestPortal() *Portal {
	for _, portal := range s.portals {
		if !portal.process.hasEnded() {
			return portal
		}
	}
	return nil
}

// RunPortal runs a command of the Portal's program, such as "migrate", and returns its output.
func (s *Stack) RunPortal(ctx context.Context, input string, arguments ...string) (string, error) {
	return runProgram(ctx, s.root, nil, input, s.program("portal"), append(arguments, "--config", portalConfig)...)
}

// SignIn signs a user of the development realm in.
func (s *Stack) SignIn(ctx context.Context, email, password string) (*User, error) {
	httpClient := &http.Client{Timeout: time.Minute}
	stranger, err := portal.New(webURL, nil, httpClient)
	if err != nil {
		return nil, err
	}
	provider, err := portal.Read[apiclient.AuthConfig](stranger.GetAuthConfig(ctx))
	if err != nil {
		return nil, err
	}
	person, err := newBrowser(email, password)
	if err != nil {
		return nil, err
	}
	refusal := make(chan error, 1)
	credentials, err := session.SignIn(ctx, httpClient, session.Client{
		IssuerURL: provider.Value.IssuerURL, ID: provider.Value.CliClientID, Scopes: provider.Value.Scopes,
	}, func(invitation session.Invitation) { refusal <- person.approve(ctx, invitation.DirectURL) })
	if err != nil {
		return nil, fmt.Errorf("sign %s in: %w", email, err)
	}
	if err := <-refusal; err != nil {
		return nil, fmt.Errorf("sign %s in: %w", email, err)
	}
	store, err := settings.Open() // The tests have set where it is.
	if err != nil {
		return nil, err
	}
	if err := store.SaveCredentials(ctx, email, credentials); err != nil {
		return nil, err
	}
	tokens := session.NewSource(store, email, httpClient)
	client, err := portal.New(webURL, tokens, httpClient)
	return &User{Client: client, tokens: tokens, http: httpClient}, err
}

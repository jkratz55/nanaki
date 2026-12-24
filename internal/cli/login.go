package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/internal/cli/session"
	"github.com/jkratz55/nanaki/internal/cli/settings"
)

func newLoginCommand(a *app) *cobra.Command {
	var server string
	command := &cobra.Command{
		Use:   "login",
		Short: "Sign in to a Portal with your browser",
		Long: "Sign in to a Portal with your browser, which can run on any device.\n\n" +
			"Each Portal gets a context, named after its host unless you choose a name with --context.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return login(command.Context(), a, server)
		},
	}
	command.Flags().StringVar(&server, "server", "", "address of the Portal; the one of the context if left out ($NANAKI_SERVER)")
	return command
}

func login(ctx context.Context, a *app, server string) error {
	store, err := settings.Open()
	if err != nil {
		return err
	}
	config, err := store.Config()
	if err != nil {
		return err
	}
	chosen, err := loginContext(a, config, server)
	if err != nil {
		return err
	}
	httpClient, err := a.httpClient()
	if err != nil {
		return err
	}
	credentials, err := signIn(ctx, a, chosen.Server, httpClient)
	if err != nil {
		return err
	}
	// Whether the Portal agrees is worth knowing before anything is stored.
	client, err := portal.New(chosen.Server, fixedToken{credentials.AccessToken}, httpClient)
	if err != nil {
		return err
	}
	me, err := portal.Read[apiclient.Me](client.GetMe(ctx))
	if err != nil {
		return err
	}
	if err := errors.Join(store.SaveCredentials(ctx, chosen.Name, credentials), store.SaveConfig(config.With(chosen))); err != nil {
		return err
	}
	a.note("Signed in to %s as %s.", chosen.Server, me.Value.User.Email)
	if os.Getenv(envToken) != "" {
		a.note("Warning: other commands use $%s instead, as long as it is set.", envToken)
	}
	return nil
}

// loginContext decides where to sign in, and what to call it.
func loginContext(a *app, config settings.Config, server string) (settings.Context, error) {
	name := cmp.Or(a.contextName, os.Getenv(envContext))
	server = cmp.Or(server, os.Getenv(envServer))
	if server == "" {
		known, found := config.Context(cmp.Or(name, config.CurrentContext))
		if !found {
			return settings.Context{}, &usageError{reason: "say where to sign in with --server", command: "nanaki login"}
		}
		return known, nil
	}
	server, err := settings.ParseServerURL(server)
	if err != nil {
		return settings.Context{}, &usageError{reason: err.Error()}
	}
	if known, found := config.ContextOf(server); found && name == "" {
		return known, nil
	}
	address, err := url.Parse(server)
	if err != nil {
		return settings.Context{}, err
	}
	return settings.Context{Name: cmp.Or(name, address.Host), Server: server}, nil
}

func signIn(ctx context.Context, a *app, server string, httpClient *http.Client) (settings.Credentials, error) {
	stranger, err := portal.New(server, nil, httpClient)
	if err != nil {
		return settings.Credentials{}, err
	}
	answer, err := portal.Read[apiclient.AuthConfig](stranger.GetAuthConfig(ctx))
	if err != nil {
		return settings.Credentials{}, err
	}
	provider := session.Client{IssuerURL: answer.Value.IssuerURL, ID: answer.Value.CliClientID, Scopes: answer.Value.Scopes}
	credentials, err := session.SignIn(ctx, httpClient, provider, func(invitation session.Invitation) {
		a.note("Open this page in a browser:")
		a.note("")
		a.note("  %s", cmp.Or(invitation.DirectURL, invitation.URL))
		a.note("")
		a.note("If it asks for a code, enter %s.", invitation.Code)
		a.note("Waiting for you to sign in ...")
	})
	if err != nil {
		return settings.Credentials{}, fmt.Errorf("sign in: %w", err)
	}
	return credentials, nil
}

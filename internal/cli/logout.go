package cli

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/session"
	"github.com/jkratz55/nanaki/internal/cli/settings"
)

// revocationTimeout limits what is only a courtesy to the identity provider.
const revocationTimeout = 10 * time.Second

func newLogoutCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Forget the tokens for the current context",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return logout(command.Context(), a)
		},
	}
}

func logout(ctx context.Context, a *app) error {
	store, err := settings.Open()
	if err != nil {
		return err
	}
	config, err := store.Config()
	if err != nil {
		return err
	}
	target, err := a.target(config)
	if err != nil {
		return err
	}
	credentials, found, err := store.Credentials(target.context)
	if err != nil {
		return err
	}
	if !found {
		a.note("You were not signed in to %s.", target.server)
		return nil
	}
	// First, so that they are gone whatever the provider says.
	if err := store.DeleteCredentials(ctx, target.context); err != nil {
		return err
	}
	httpClient, err := a.httpClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, revocationTimeout)
	defer cancel()
	if err := session.Revoke(ctx, httpClient, credentials); err != nil {
		a.note("Warning: the tokens are deleted here, but may still be valid for a while: %s", err)
	}
	a.note("Signed out of %s.", target.server)
	return nil
}

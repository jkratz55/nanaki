package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

const (
	fieldPassword = "password"
	fieldUsername = "username"
	fieldURL      = "url"
)

func newInstanceCredentialsCommand(a *app) *cobra.Command {
	var field string
	command := &cobra.Command{
		Use:   "credentials <instance>",
		Short: "Reveal the password of an instance, which is recorded",
		Example: "  nanaki instance credentials prod/orders-cache\n" +
			"  redis-cli -u \"$(nanaki instance credentials prod/orders-cache --field url)\"",
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			switch field {
			case "", fieldPassword, fieldUsername, fieldURL:
				return revealCredentials(command.Context(), a, arguments[0], field)
			default:
				return &usageError{reason: fmt.Sprintf("--field: unknown field %q: use password, username or url", field)}
			}
		},
	}
	command.Flags().StringVar(&field, "field", "", "print nothing but this: password, username or url")
	completeWith(command, "field", fieldPassword, fieldUsername, fieldURL)
	return command
}

func revealCredentials(ctx context.Context, a *app, reference, field string) error {
	client, err := a.portal()
	if err != nil {
		return err
	}
	instance, err := findInstance(ctx, client, reference)
	if err != nil {
		return err
	}
	connection := instance.Value.Connection
	if field == fieldURL && connection.Primary == nil { // Before anything is revealed for nothing.
		return errors.New("the instance has no address for clients, only Sentinels, so there is no URL")
	}
	revealed, err := portal.Read[apiclient.RevealedCredentials](client.RevealInstanceCredentials(ctx, instance.Value.ID))
	if err != nil {
		return err
	}
	credentials := revealed.Value
	switch field {
	case fieldPassword:
		return printExactly(a, credentials.Password)
	case fieldUsername:
		return printExactly(a, credentials.Username)
	case fieldURL:
		return printExactly(a, connectionURL(connection, credentials))
	}
	return a.print(revealed.Raw, func(printer *output.Printer) {
		fields := []output.Field{
			{Label: "Username", Value: output.OrDash(credentials.Username)},
			{Label: "Password", Value: output.OrDash(credentials.Password)},
		}
		if connection.Primary != nil {
			fields = append(fields, output.Field{Label: "URL", Value: output.Text(connectionURL(connection, credentials))})
		}
		printer.Fields(fields)
	})
}

// printExactly prints a value for another program, without making anything visible that a
// terminal would interpret.
func printExactly(a *app, value string) error {
	_, err := fmt.Fprintln(a.out, value)
	return err
}

// connectionURL returns the address with the password, in the form that clients of Redis
// understand. The connection must have a primary.
func connectionURL(connection apiclient.InstanceConnection, credentials apiclient.RevealedCredentials) string {
	scheme := "redis"
	if connection.TLS {
		scheme = "rediss"
	}
	username := credentials.Username
	if username == "" {
		username = "default"
	}
	address := url.URL{
		Scheme: scheme, User: url.UserPassword(username, credentials.Password),
		Host: net.JoinHostPort(connection.Primary.Host, strconv.Itoa(connection.Primary.Port)),
	}
	return address.String()
}

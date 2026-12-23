package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

func newWhoamiCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show who you are signed in as, and your teams",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			client, err := a.portal()
			if err != nil {
				return err
			}
			me, err := portal.Read[apiclient.Me](client.GetMe(command.Context()))
			if err != nil {
				return err
			}
			return a.print(me.Raw, func(printer *output.Printer) { describeMe(printer, client.Server, me.Value) })
		},
	}
}

func describeMe(printer *output.Printer, server string, me apiclient.Me) {
	role := "user"
	if me.User.IsAdmin {
		role = "platform administrator"
	}
	printer.Fields([]output.Field{
		{Label: "Name", Value: output.OrDash(me.User.Name)},
		{Label: "E-mail", Value: output.Text(me.User.Email)},
		{Label: "Role", Value: output.Text(role)},
		{Label: "Portal", Value: output.Text(strings.TrimSuffix(server, "/api/v1/"))},
	})
	if len(me.Teams) == 0 {
		return
	}
	printer.Title("Teams")
	rows := make([][]output.Cell, len(me.Teams))
	for i, team := range me.Teams {
		rows[i] = []output.Cell{output.Text(team.Slug), output.Text(team.Name), output.Text(string(team.Role))}
	}
	printer.Table(output.Columns("TEAM", "NAME", "ROLE"), rows)
}

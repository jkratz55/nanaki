package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/settings"
)

func newContextCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "context", Short: "Switch between Portals"}
	command.AddCommand(&cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the Portals that you have signed in to",
		Args:    cobra.NoArgs,
		RunE:    func(*cobra.Command, []string) error { return listContexts(a) },
	}, &cobra.Command{
		Use:   "use <name>",
		Short: "Make another context the current one",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, arguments []string) error { return useContext(a, arguments[0]) },
	})
	return command
}

func listContexts(a *app) error {
	store, err := settings.Open()
	if err != nil {
		return err
	}
	config, err := store.Config()
	if err != nil {
		return err
	}
	if len(config.Contexts) == 0 {
		config.Contexts = []settings.Context{} // An empty list in JSON.
		a.note("There are no contexts yet. \"nanaki login\" adds one.")
	}
	rows := make([][]output.Cell, len(config.Contexts))
	for i, context := range config.Contexts {
		_, isSignedIn, err := store.Credentials(context.Name)
		if err != nil {
			return err
		}
		mark, login := "", output.Cell{Text: "no", Tone: output.ToneMuted}
		if context.Name == config.CurrentContext {
			mark = "*"
		}
		if isSignedIn {
			login = output.Text("yes")
		}
		rows[i] = []output.Cell{output.Text(mark), output.Text(context.Name), output.Text(context.Server), login}
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return a.print(raw, func(printer *output.Printer) {
		if len(rows) > 0 {
			printer.Table(output.Columns("CURRENT", "NAME", "SERVER", "SIGNED IN"), rows)
		}
	})
}

func useContext(a *app, name string) error {
	store, err := settings.Open()
	if err != nil {
		return err
	}
	config, err := store.Config()
	if err != nil {
		return err
	}
	context, found := config.Context(name)
	if !found {
		return &usageError{reason: fmt.Sprintf("there is no context %q", name)}
	}
	config.CurrentContext = name
	if err := store.SaveConfig(config); err != nil {
		return err
	}
	a.note("Commands now go to %s.", context.Server)
	return nil
}

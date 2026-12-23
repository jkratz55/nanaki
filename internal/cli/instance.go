package cli

import (
	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
)

func newInstanceCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "instance", Aliases: []string{"instances"}, Short: "Work with Redis and Dragonfly instances"}
	command.AddCommand(
		newInstanceListCommand(a), newInstanceGetCommand(a), newInstanceCreateCommand(a), newInstanceUpdateCommand(a),
		newInstanceDeleteCommand(a), newInstanceRestartCommand(a), newInstanceFlushCommand(a), newInstanceRotateCommand(a),
		newInstanceCredentialsCommand(a), newInstanceDiagnoseCommand(a), newInstanceMetricsCommand(a),
	)
	return command
}

// pointerTo returns nil for the zero value, which means that a property is left out.
func pointerTo[T comparable](value T) *T {
	var zero T
	if value == zero {
		return nil
	}
	return &value
}

// noteWarnings passes on what the Portal wants the user to know about an accepted request.
func noteWarnings(a *app, warnings []apiclient.Warning) {
	for _, warning := range warnings {
		a.note("Warning: %s", warning.Message)
	}
}

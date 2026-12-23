package cli

import (
	"context"
	"encoding/json"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

func newInstanceDeleteCommand(a *app) *cobra.Command {
	var (
		isAgreed bool
		reason   string
		flags    waitFlags
	)
	command := &cobra.Command{
		Use:   "delete <instance>",
		Short: "Delete an instance and all of its data",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return deleteInstance(command.Context(), a, arguments[0], reason, isAgreed, flags)
		},
	}
	addYesFlag(command, &isAgreed)
	command.Flags().StringVar(&reason, "reason", "", "note for reviewers")
	flags.add(command, "the instance is gone")
	return command
}

func addYesFlag(command *cobra.Command, isAgreed *bool) {
	command.Flags().BoolVarP(isAgreed, "yes", "y", false, "do not ask")
}

func deleteInstance(ctx context.Context, a *app, reference, reason string, isAgreed bool, flags waitFlags) error {
	client, err := a.portal()
	if err != nil {
		return err
	}
	instance, err := findInstance(ctx, client, reference)
	if err != nil {
		return err
	}
	name := instance.Value.Name
	if !isAgreed {
		consequences := "This deletes " + referenceTo(instance.Value.Environment, name) + " and all of its data. It cannot be undone."
		if err := a.confirmName(ctx, consequences, name); err != nil {
			return err
		}
	}
	deletion, err := portal.Read[apiclient.InstanceDeletion](client.DeleteInstance(ctx, instance.Value.ID,
		apiclient.DeleteInstanceRequest{ConfirmName: name, Reason: pointerTo(reason)}))
	if err != nil {
		return err
	}
	change := deletion.Value.ChangeRequest
	if !flags.wait {
		return printChangeID(a, deletion.Raw, change)
	}
	a.note("Change request %s", change.ID)
	applied, err := newWaiter(a, client, flags).untilApplied(ctx, change.ID)
	if err != nil {
		return err
	}
	a.note("The instance is deleted.")
	if a.format == output.FormatTable {
		return nil
	}
	return printChange(a, applied)
}

// printChangeID prints only the ID, which is what a script needs to go on.
func printChangeID(a *app, raw json.RawMessage, change apiclient.ChangeRequest) error {
	if a.format == output.FormatTable {
		a.note("This is the change request. Follow it with \"nanaki change get\", or use --wait next time.")
	}
	return a.print(raw, func(printer *output.Printer) { printer.Line(change.ID.String()) })
}

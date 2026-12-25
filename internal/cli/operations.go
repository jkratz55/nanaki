package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

// operationCall is an operation that a command is about to begin.
type operationCall struct {
	reference string // the instance
	request   apiclient.CreateOperationRequest
	// consequences tells what happens, before the user is asked. The name has to be typed if
	// needsName says so.
	consequences func(instance apiclient.InstanceDetail) string
	needsName    func(instance apiclient.InstanceDetail) bool
	isAgreed     bool
	waitFlags
}

func always(apiclient.InstanceDetail) bool { return true }

func isProduction(instance apiclient.InstanceDetail) bool {
	return instance.Environment != nil && instance.Environment.Production
}

// losesDataOnRestart reports whether only the memory of the one pod has the data.
func losesDataOnRestart(instance apiclient.InstanceDetail) bool {
	return instance.Replicas < 2 && instance.Dragonfly != nil && instance.Dragonfly.SnapshotStorageGb == nil
}

func newInstanceRestartCommand(a *app) *cobra.Command {
	call := operationCall{
		request: apiclient.CreateOperationRequest{Kind: apiclient.CreateOperationRequestKindRestart},
		consequences: func(instance apiclient.InstanceDetail) string {
			text := "All pods of " + referenceTo(instance.Environment, instance.Name) + " are replaced, one after the other."
			if instance.Replicas < 2 {
				text += " There is only one, so it cannot be used until the new one is ready."
			}
			if losesDataOnRestart(instance) {
				text += " ALL ITS DATA WILL BE LOST, because there are no snapshots."
			}
			return text
		},
		needsName: func(instance apiclient.InstanceDetail) bool {
			return isProduction(instance) || losesDataOnRestart(instance)
		},
	}
	command := &cobra.Command{
		Use:   "restart <instance>",
		Short: "Replace all pods of an instance, one after the other",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			call.reference = arguments[0]
			return operate(command.Context(), a, call)
		},
	}
	addYesFlag(command, &call.isAgreed)
	call.add(command, "all pods are replaced")
	return command
}

func newInstanceFlushCommand(a *app) *cobra.Command {
	var database int
	call := operationCall{
		request: apiclient.CreateOperationRequest{Kind: apiclient.CreateOperationRequestKindFlush}, needsName: always,
	}
	command := &cobra.Command{
		Use:   "flush <instance>",
		Short: "Delete all data of an instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			call.reference, call.wait = arguments[0], true
			what := "all data"
			if command.Flags().Changed("db") {
				call.request.Params = &apiclient.OperationParams{DB: &database}
				what = fmt.Sprintf("all data in database %d", database)
			}
			call.consequences = func(instance apiclient.InstanceDetail) string {
				return "This deletes " + what + " of " + referenceTo(instance.Environment, instance.Name) + ". It cannot be undone."
			}
			return operate(command.Context(), a, call)
		},
	}
	command.Flags().IntVar(&database, "db", 0, "only the database with this number, instead of all")
	addYesFlag(command, &call.isAgreed)
	call.addTimeout(command)
	return command
}

func newInstanceRotateCommand(a *app) *cobra.Command {
	call := operationCall{
		request: apiclient.CreateOperationRequest{Kind: apiclient.CreateOperationRequestKindRotateCredentials},
		consequences: func(instance apiclient.InstanceDetail) string {
			text := "This replaces the password of " + referenceTo(instance.Environment, instance.Name) + ". "
			if instance.Engine == apiclient.EngineDragonfly {
				return text + "New connections need the new one at once."
			}
			return text + "The old one works for a while, so that clients can change over."
		},
		needsName: always,
	}
	command := &cobra.Command{
		Use:   "rotate-password <instance>",
		Short: "Replace the password of an instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			call.reference = arguments[0]
			return operate(command.Context(), a, call)
		},
	}
	addYesFlag(command, &call.isAgreed)
	call.add(command, "the new password is in use")
	return command
}

// operate begins an operation once the user has agreed.
func operate(ctx context.Context, a *app, call operationCall) error {
	client, err := a.portal()
	if err != nil {
		return err
	}
	answer, err := findInstance(ctx, client, call.reference)
	if err != nil {
		return err
	}
	instance := answer.Value
	switch {
	case call.isAgreed:
	case call.needsName(instance):
		err = a.confirmName(ctx, call.consequences(instance), instance.Name)
	default:
		err = a.confirm(ctx, call.consequences(instance)+" Go on?")
	}
	if err != nil {
		return err
	}
	call.request.ConfirmName = &instance.Name
	operation, err := portal.Read[apiclient.Operation](client.CreateOperation(ctx, instance.ID, call.request))
	if err != nil {
		return err
	}
	if call.wait {
		if operation, err = newWaiter(a, client, call.waitFlags).untilFinished(ctx, operation.Value.ID); err != nil {
			return err
		}
		return a.print(operation.Raw, func(printer *output.Printer) { describeResult(printer, operation.Value) })
	}
	if a.format == output.FormatTable {
		a.note("This is the operation. Follow it with \"nanaki operation get --wait\".")
	}
	return a.print(operation.Raw, func(printer *output.Printer) { printer.Line(operation.Value.ID.String()) })
}

func newOperationCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "operation", Aliases: []string{"operations"}, Short: "Follow restarts, flushes and so on"}
	var flags waitFlags
	get := &cobra.Command{
		Use:   "get <id>",
		Short: "Show an operation and its result",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return getOperation(command.Context(), a, arguments[0], flags)
		},
	}
	flags.add(get, "the operation has finished")
	command.AddCommand(get)
	return command
}

func getOperation(ctx context.Context, a *app, reference string, flags waitFlags) error {
	id, err := parseID(reference)
	if err != nil {
		return err
	}
	client, err := a.portal()
	if err != nil {
		return err
	}
	operation, err := portal.Read[apiclient.Operation](client.GetOperation(ctx, id, &apiclient.GetOperationParams{}))
	if err != nil {
		return err
	}
	var outcome error
	if flags.wait {
		operation, outcome = newWaiter(a, client, flags).untilFinished(ctx, id)
		if operation.Raw == nil || !isFinished(operation.Value.Status) {
			return outcome
		}
	}
	// What has failed is shown like everything else.
	if err := a.print(operation.Raw, func(printer *output.Printer) { describeOperation(printer, operation.Value) }); err != nil {
		return err
	}
	return outcome
}

func describeOperation(printer *output.Printer, operation apiclient.Operation) {
	kind := string(operation.Kind)
	if operation.Params.Diagnostic != nil {
		kind += " " + string(*operation.Params.Diagnostic)
	}
	fields := []output.Field{
		{Label: "Operation", Value: output.Text(kind)},
		{Label: "ID", Value: output.Text(operation.ID.String())},
		{Label: "Instance", Value: output.Text(operation.InstanceID.String())},
		{Label: "Status", Value: operationStatus(operation.Status)},
		{Label: "Requested", Value: output.Text(output.Time(&operation.CreatedAt) + requestedBy(operation.RequestedBy))},
		{Label: "Finished", Value: output.Text(output.Time(operation.FinishedAt))},
	}
	if operation.ErrorMessage != nil {
		fields = append(fields, output.Field{Label: "Error", Value: output.Cell{Text: *operation.ErrorMessage, Tone: output.ToneBad}})
	}
	printer.Fields(fields)
	if len(operation.Progress) > 0 {
		printer.Title("Progress")
	}
	for _, step := range operation.Progress {
		printer.Line(output.Time(&step.At) + "  " + step.Message)
	}
	if operation.Result != nil {
		printer.Title("Result")
		describeResult(printer, operation)
	}
}

func requestedBy(user *apiclient.UserRef) string {
	if user == nil {
		return ""
	}
	return " by " + user.Email
}

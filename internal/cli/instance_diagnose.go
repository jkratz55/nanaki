package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

// diagnosticKinds are the names of the diagnostics, as they are entered.
var diagnosticKinds = []string{
	"info", "slowlog", "latency", "memory-stats", "memory-doctor", "client-list", "config", "sentinel", "ping", "events", "logs",
}

// diagnosticFlags are the parameters of all diagnostics. The Portal refuses those that do
// not belong to the chosen one.
type diagnosticFlags struct {
	pod, event, container string
	count, tail           int
	isPrevious            bool
	waitFlags
}

func newInstanceDiagnoseCommand(a *app) *cobra.Command {
	var flags diagnosticFlags
	command := &cobra.Command{
		Use:   "diagnose <instance> <kind>",
		Short: "Look into an instance",
		Long:  "Look into an instance. The kinds are:\n\n  " + strings.Join(diagnosticKinds, ", "),
		Example: "  nanaki instance diagnose prod/orders-cache slowlog --count 20\n" +
			"  nanaki instance diagnose prod/orders-cache logs --pod orders-cache-server-0 --tail 50",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeDiagnostic,
		RunE: func(command *cobra.Command, arguments []string) error {
			kind := apiclient.DiagnosticKind(strings.ReplaceAll(arguments[1], "-", "_"))
			if !kind.Valid() {
				return &usageError{reason: fmt.Sprintf("unknown kind %q: use one of %s", arguments[1], strings.Join(diagnosticKinds, ", "))}
			}
			return diagnose(command.Context(), a, arguments[0], flags.params(kind, command.Flags().Changed), flags.waitFlags)
		},
	}
	set := command.Flags()
	set.StringVar(&flags.pod, "pod", "", "ask this pod instead of the master; needed for logs")
	set.IntVar(&flags.count, "count", 0, "slowlog: how many entries")
	set.StringVar(&flags.event, "event", "", "latency: also show the history of this event")
	set.StringVar(&flags.container, "container", "", "logs: another container than the main one")
	set.IntVar(&flags.tail, "tail", 0, "logs: how many lines")
	set.BoolVar(&flags.isPrevious, "previous", false, "logs: of the container before its last restart")
	flags.addTimeout(command)
	return command
}

func completeDiagnostic(_ *cobra.Command, arguments []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(arguments) == 1 {
		return diagnosticKinds, cobra.ShellCompDirectiveNoFileComp
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

func (f *diagnosticFlags) params(kind apiclient.DiagnosticKind, isSet func(flag string) bool) apiclient.OperationParams {
	params := apiclient.OperationParams{Diagnostic: &kind}
	if isSet("pod") {
		params.Pod = &f.pod
	}
	if isSet("count") {
		params.Count = &f.count
	}
	if isSet("event") {
		params.Event = &f.event
	}
	if isSet("container") {
		params.Container = &f.container
	}
	if isSet("tail") {
		params.TailLines = &f.tail
	}
	if isSet("previous") {
		params.Previous = &f.isPrevious
	}
	return params
}

func diagnose(ctx context.Context, a *app, reference string, params apiclient.OperationParams, flags waitFlags) error {
	client, err := a.portal()
	if err != nil {
		return err
	}
	instance, err := findInstance(ctx, client, reference)
	if err != nil {
		return err
	}
	operation, err := portal.Read[apiclient.Operation](client.CreateOperation(ctx, instance.Value.ID,
		apiclient.CreateOperationRequest{Kind: apiclient.CreateOperationRequestKindDiagnostic, Params: &params}))
	if err != nil {
		return err
	}
	if operation, err = newWaiter(a, client, flags).untilFinished(ctx, operation.Value.ID); err != nil {
		return err
	}
	return a.print(operation.Raw, func(printer *output.Printer) { describeResult(printer, operation.Value) })
}

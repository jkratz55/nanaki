package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

const defaultChangeLimit = 50

func newChangeCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "change", Aliases: []string{"changes"}, Short: "Follow changes of instances"}
	command.AddCommand(newChangeListCommand(a), &cobra.Command{
		Use:   "get <id>",
		Short: "Show a change request and what it changes",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return withChange(a, arguments[0], func(client *portal.Client, id apiclient.ID) (*http.Response, error) {
				return client.GetChangeRequest(command.Context(), id)
			})
		},
	}, &cobra.Command{
		Use:   "cancel <id>",
		Short: "Withdraw a change request before it is merged",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return withChange(a, arguments[0], func(client *portal.Client, id apiclient.ID) (*http.Response, error) {
				return client.CancelChangeRequest(command.Context(), id)
			})
		},
	})
	return command
}

// withChange sends a request that is answered with a change request, and prints that.
func withChange(a *app, reference string, call func(client *portal.Client, id apiclient.ID) (*http.Response, error)) error {
	id, err := parseID(reference)
	if err != nil {
		return err
	}
	client, err := a.portal()
	if err != nil {
		return err
	}
	change, err := portal.Read[apiclient.ChangeRequest](call(client, id))
	if err != nil {
		return err
	}
	return printChange(a, change)
}

func newChangeListCommand(a *app) *cobra.Command {
	var (
		statuses []string
		isMine   bool
		limit    int
	)
	command := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List change requests, the latest first",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if limit < 1 {
				return &usageError{reason: "--limit must be at least 1"}
			}
			wanted, err := parseStatuses[apiclient.ChangeRequestStatus](statuses)
			if err != nil {
				return err
			}
			query := apiclient.ListChangeRequestsParams{Status: wanted, RequestedByMe: pointerTo(isMine)}
			return listChanges(command.Context(), a, query, limit)
		},
	}
	flags := command.Flags()
	flags.StringSliceVar(&statuses, "status", nil, "only with this status, such as awaiting_approval; can be repeated")
	flags.BoolVar(&isMine, "mine", false, "only what you have requested yourself")
	flags.IntVar(&limit, "limit", defaultChangeLimit, "how many to list at most")
	completeWith(command, "status", "pending", "pr_open", "awaiting_approval", "merged", "applied", "declined", "cancelled", "failed", "superseded")
	return command
}

func listChanges(ctx context.Context, a *app, query apiclient.ListChangeRequestsParams, limit int) error {
	client, err := a.portal()
	if err != nil {
		return err
	}
	list, err := portal.ReadList[apiclient.ChangeRequest](limit, func(page, pageSize int) (*http.Response, error) {
		query.Page, query.PageSize = &page, &pageSize
		return client.ListChangeRequests(ctx, &query)
	})
	if err != nil {
		return err
	}
	if len(list.Items) == 0 {
		a.note("No change requests.")
	} else if len(list.Items) < list.Total {
		a.note("These are the latest %d of %d. Use --limit to see more.", len(list.Items), list.Total)
	}
	return a.print(list.Raw, func(printer *output.Printer) { describeChanges(printer, list.Items) })
}

func describeChanges(printer *output.Printer, changes []apiclient.ChangeRequest) {
	if len(changes) == 0 {
		return
	}
	rows := make([][]output.Cell, len(changes))
	for i, change := range changes {
		rows[i] = []output.Cell{
			output.Text(change.ID.String()), output.Text(change.Instance.Name), output.Text(string(change.Type)), changeStatus(change.Status),
			output.Text(requesterOf(change)), output.Text(output.Time(&change.CreatedAt)),
		}
	}
	printer.Table(output.Columns("ID", "INSTANCE", "TYPE", "STATUS", "REQUESTED BY", "CREATED"), rows)
}

func requesterOf(change apiclient.ChangeRequest) string {
	if change.RequestedBy == nil {
		return "Git"
	}
	return change.RequestedBy.Email
}

func printChange(a *app, change changeAnswer) error {
	return a.print(change.Raw, func(printer *output.Printer) { describeChange(printer, change.Value) })
}

func describeChange(printer *output.Printer, change apiclient.ChangeRequest) {
	fields := []output.Field{
		{Label: "Change request", Value: output.Text(change.ID.String())},
		{Label: "Instance", Value: output.Text(fmt.Sprintf("%s (%s)", change.Instance.Name, change.Instance.Engine))},
		{Label: "Type", Value: output.Text(string(change.Type))},
		{Label: "Status", Value: changeStatus(change.Status)},
	}
	add := func(label, value string, tone output.Tone) {
		if value != "" {
			fields = append(fields, output.Field{Label: label, Value: output.Cell{Text: value, Tone: tone}})
		}
	}
	if change.PendingAction != nil {
		add("Going on", string(*change.PendingAction), output.ToneBusy)
	}
	add("Error", orEmpty(change.Error), output.ToneBad)
	add("Not merged because", orEmpty(change.MergeBlockedReason), output.ToneWarn)
	if change.ApplyDelayed {
		add("Delayed", "merged a while ago, but the cluster still has not got it", output.ToneWarn)
	}
	add("Requested by", requesterOf(change), output.ToneNone)
	add("Reason", change.Reason, output.ToneNone)
	if change.PullRequest != nil {
		add("Pull request", change.PullRequest.URL, output.ToneNone)
	}
	if change.Approval != nil {
		add("Approved by", change.Approval.By+", "+output.Time(&change.Approval.At), output.ToneNone)
	}
	add("Created", output.Time(&change.CreatedAt), output.ToneNone)
	if change.MergedAt != nil {
		add("Merged", output.Time(change.MergedAt), output.ToneNone)
	}
	if change.AppliedAt != nil {
		add("Applied", output.Time(change.AppliedAt), output.ToneNone)
	}
	for _, consequence := range change.Consequences {
		tone := output.ToneNone
		if consequence.Code == apiclient.ConsequenceCodeDataLoss || consequence.Code == apiclient.ConsequenceCodeManualEditsOverwritten {
			tone = output.ToneBad
		}
		add("Consequence", consequence.Message, tone)
	}
	printer.Fields(fields)
	if len(change.Diff) == 0 {
		return
	}
	rows := make([][]output.Cell, len(change.Diff))
	for i, field := range change.Diff {
		rows[i] = []output.Cell{output.Text(field.Field), output.OrDash(valueOf(field.From)), output.OrDash(valueOf(field.To))}
	}
	printer.Title("Changes")
	printer.Table(output.Columns("FIELD", "FROM", "TO"), rows)
}

// valueOf writes a value of a specification, which may be of any type.
func valueOf(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case string:
		return value
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return fmt.Sprint(value)
		}
		return string(encoded)
	}
}

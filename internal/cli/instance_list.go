package cli

import (
	"context"
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

// instanceFilter is what the flags of the list say.
type instanceFilter struct {
	engine, environment, team string
	statuses                  []string
	isUnmanaged               bool
}

func newInstanceListCommand(a *app) *cobra.Command {
	var filter instanceFilter
	command := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the instances that you can see",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return listInstances(command.Context(), a, filter)
		},
	}
	flags := command.Flags()
	addEngineFlag(command, &filter.engine)
	flags.StringVar(&filter.environment, "env", "", "only in this environment")
	flags.StringVar(&filter.team, "team", "", "only of the team with this identifier")
	flags.StringSliceVar(&filter.statuses, "status", nil, "only with this status, such as ready; can be repeated")
	flags.BoolVar(&filter.isUnmanaged, "unmanaged", false, "only instances that Nanaki has found but does not manage")
	completeWith(command, "status", "requested", "provisioning", "ready", "updating", "degraded", "failed", "deleting", "missing")
	return command
}

func listInstances(ctx context.Context, a *app, filter instanceFilter) error {
	query, err := instanceQuery(filter)
	if err != nil {
		return err
	}
	client, err := a.portal()
	if err != nil {
		return err
	}
	if filter.environment != "" {
		id, err := environmentID(ctx, client, filter.environment)
		if err != nil {
			return err
		}
		query.EnvironmentID = &id
	}
	if filter.team != "" {
		id, err := teamID(ctx, client, filter.team)
		if err != nil {
			return err
		}
		query.TeamID = &id
	}
	list, err := portal.ReadList[apiclient.InstanceSummary](0, func(page, pageSize int) (*http.Response, error) {
		query.Page, query.PageSize = &page, &pageSize
		return client.ListInstances(ctx, &query)
	})
	if err != nil {
		return err
	}
	if len(list.Items) == 0 {
		a.note("No instances.")
	}
	return a.print(list.Raw, func(printer *output.Printer) { describeInstances(printer, list.Items) })
}

func instanceQuery(filter instanceFilter) (apiclient.ListInstancesParams, error) {
	var query apiclient.ListInstancesParams
	engine, err := parseEngine(filter.engine)
	if err != nil {
		return query, err
	}
	query.Engine = engine
	if filter.isUnmanaged {
		isManaged := false
		query.Managed = &isManaged
	}
	query.Status, err = parseStatuses[apiclient.InstanceStatus](filter.statuses)
	return query, err
}

// parseStatuses returns nil if there are none.
func parseStatuses[T interface {
	~string
	Valid() bool
}](texts []string) (*[]T, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	statuses := make([]T, len(texts))
	for i, text := range texts {
		statuses[i] = T(text)
		if !statuses[i].Valid() {
			return nil, &usageError{reason: fmt.Sprintf("unknown status %q", text)}
		}
	}
	return &statuses, nil
}

func describeInstances(printer *output.Printer, instances []apiclient.InstanceSummary) {
	if len(instances) == 0 {
		return
	}
	rows := make([][]output.Cell, len(instances))
	for i, instance := range instances {
		team := "-"
		if instance.Team != nil {
			team = instance.Team.Slug
		}
		status := instanceStatus(instance.Status)
		if instance.Stale {
			status = output.Cell{Text: status.Text + " (disconnected)", Tone: output.ToneWarn}
		}
		rows[i] = []output.Cell{
			output.Text(referenceTo(instance.Environment, instance.Name)), output.Text(string(instance.Engine)), status,
			output.OrDash(instance.Version), output.Text(output.Memory(instance.MemoryMb)),
			output.Text(fmt.Sprintf("%d/%d", instance.ReadyReplicas, instance.Replicas)),
			output.Text(yesNo(instance.TLS)), output.Text(team), output.Text(yesNo(instance.Managed)),
		}
	}
	columns := output.Columns("INSTANCE", "ENGINE", "STATUS", "VERSION", "MEMORY", "READY", "TLS", "TEAM", "MANAGED")
	columns[4].IsNumber = true
	printer.Table(columns, rows)
}

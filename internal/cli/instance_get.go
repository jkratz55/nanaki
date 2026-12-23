package cli

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
)

func newInstanceGetCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "get <instance>",
		Short: "Show everything about an instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			client, err := a.portal()
			if err != nil {
				return err
			}
			instance, err := findInstance(command.Context(), client, arguments[0])
			if err != nil {
				return err
			}
			return printInstance(a, instance)
		},
	}
}

func printInstance(a *app, instance instanceAnswer) error {
	return a.print(instance.Raw, func(printer *output.Printer) {
		describeInstance(printer, instance.Value)
		describeConnection(printer, instance.Value)
		describePods(printer, instance.Value.Pods)
		describeConditions(printer, instance.Value.Conditions)
	})
}

func describeInstance(printer *output.Printer, instance apiclient.InstanceDetail) {
	status := instanceStatus(instance.Status)
	status.Text = withDetail(status.Text, instance.StatusMessage)
	fields := []output.Field{
		{Label: "Instance", Value: output.Text(referenceTo(instance.Environment, instance.Name))},
		{Label: "ID", Value: output.Text(instance.ID.String())},
		{Label: "Status", Value: status},
	}
	add := func(label, value string) {
		fields = append(fields, output.Field{Label: label, Value: output.OrDash(value)})
	}
	warn := func(label, value string) {
		fields = append(fields, output.Field{Label: label, Value: output.Cell{Text: value, Tone: output.ToneWarn}})
	}
	if instance.Stale {
		warn("Cluster", "disconnected since "+output.Time(instance.Cluster.DisconnectedAt)+", so this may be out of date")
	}
	if change := instance.OpenChangeRequest; change != nil {
		add("Open change", fmt.Sprintf("%s %s, %s", change.Type, change.ID, change.Status))
	}
	if operation := instance.ActiveOperation; operation != nil {
		add("Going on", fmt.Sprintf("%s %s, %s", operation.Kind, operation.ID, operation.Status))
	}
	if instance.ManifestDrift {
		warn("Edited", "somebody has edited the file in the fleet repository")
	}
	add("Engine", string(instance.Engine)+" "+instance.Version)
	add("Managed", yesNo(instance.Managed))
	if instance.Team != nil {
		add("Team", instance.Team.Slug)
	}
	if instance.CostCenter != nil {
		add("Cost center", instance.CostCenter.Code)
	}
	add("Namespace", fmt.Sprintf("%s in cluster %s", instance.Namespace, instance.Cluster.Name))
	add("Memory", output.Memory(instance.MemoryMb)+" per pod")
	add("Pods", fmt.Sprintf("%d of %d ready", instance.ReadyReplicas, instance.Replicas))
	if instance.StorageGb != nil {
		add("Storage", strconv.Itoa(*instance.StorageGb)+"Gi per pod")
	}
	if dragonfly := instance.Dragonfly; dragonfly != nil {
		add("Shards", strconv.Itoa(dragonfly.Shards))
		add("Snapshots", describeSnapshots(*dragonfly))
		if dragonfly.TieringStorageGb != nil {
			add("Tiering", strconv.Itoa(*dragonfly.TieringStorageGb)+"Gi per pod")
		}
	}
	printer.Fields(fields)
	if spec := instance.DesiredSpec; spec != nil && spec.Config != nil && len(*spec.Config) > 0 {
		printer.Title("Settings")
		describeMap(printer, *spec.Config)
	}
}

func describeSnapshots(dragonfly apiclient.InstanceDragonfly) string {
	switch {
	case dragonfly.SnapshotStorageGb == nil:
		return "none"
	case orEmpty(dragonfly.SnapshotCron) == "":
		return fmt.Sprintf("when a pod stops, %dGi", *dragonfly.SnapshotStorageGb)
	default:
		return fmt.Sprintf("%s, %dGi", *dragonfly.SnapshotCron, *dragonfly.SnapshotStorageGb)
	}
}

func describeMap(printer *output.Printer, values map[string]string) {
	fields := make([]output.Field, 0, len(values))
	for _, key := range slices.Sorted(maps.Keys(values)) {
		fields = append(fields, output.Field{Label: key, Value: output.Text(values[key])})
	}
	printer.Fields(fields)
}

func describeConnection(printer *output.Printer, instance apiclient.InstanceDetail) {
	connection := instance.Connection
	endpoint := func(endpoint *apiclient.Endpoint) output.Cell {
		if endpoint == nil {
			return output.OrDash("")
		}
		return output.Text(fmt.Sprintf("%s:%d", endpoint.Host, endpoint.Port))
	}
	fields := []output.Field{{Label: "Primary", Value: endpoint(connection.Primary)}}
	if connection.ReadOnly != nil {
		fields = append(fields, output.Field{Label: "Read-only", Value: endpoint(connection.ReadOnly)})
	}
	if sentinel := connection.Sentinel; sentinel != nil {
		text := fmt.Sprintf("%s:%d, master group %s", sentinel.Host, sentinel.Port, sentinel.MasterGroup)
		fields = append(fields, output.Field{Label: "Sentinel", Value: output.Text(text)})
	}
	tls := yesNo(connection.TLS)
	if connection.CertificateNotAfter != nil {
		tls += ", certificate valid until " + output.Time(connection.CertificateNotAfter)
	}
	fields = append(fields, output.Field{Label: "TLS", Value: output.Text(tls)},
		output.Field{Label: "Password", Value: output.Text(yesNo(connection.AuthEnabled))})
	if vault := connection.KeyVault; vault.Configured {
		cell := output.Text(vault.SecretName)
		if !vault.Synced {
			cell = output.Cell{Text: withDetail(vault.SecretName+", not up to date", vault.Message), Tone: output.ToneWarn}
		}
		fields = append(fields, output.Field{Label: "Key Vault secret", Value: cell})
	}
	printer.Title("Connection")
	printer.Fields(fields)
}

func describePods(printer *output.Printer, pods []apiclient.InstancePod) {
	if len(pods) == 0 {
		return
	}
	rows := make([][]output.Cell, len(pods))
	for i, pod := range pods {
		role := string(pod.Component)
		if pod.Role != nil {
			role = string(*pod.Role)
		}
		ready := output.Cell{Text: "yes", Tone: output.ToneGood}
		if !pod.Ready {
			ready = output.Cell{Text: withDetail("no", pod.WaitingReason), Tone: output.ToneWarn}
		}
		rows[i] = []output.Cell{
			output.Text(pod.Name), output.Text(role), ready, output.Number(pod.Restarts), output.Text(output.Time(pod.StartedAt)), output.OrDash(pod.Node),
		}
	}
	printer.Title("Pods")
	columns := output.Columns("POD", "ROLE", "READY", "RESTARTS", "STARTED", "NODE")
	columns[3].IsNumber = true
	printer.Table(columns, rows)
}

func describeConditions(printer *output.Printer, conditions []apiclient.InstanceCondition) {
	if len(conditions) == 0 {
		return
	}
	rows := make([][]output.Cell, len(conditions))
	for i, condition := range conditions {
		rows[i] = []output.Cell{
			output.Text(condition.Type), output.Text(string(condition.Status)), output.OrDash(condition.Reason), output.OrDash(condition.Message),
		}
	}
	printer.Title("Conditions")
	printer.Table(output.Columns("CONDITION", "STATUS", "REASON", "MESSAGE"), rows)
}

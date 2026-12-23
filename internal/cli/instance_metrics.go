package cli

import (
	"context"
	"fmt"
	"math"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

func newInstanceMetricsCommand(a *app) *cobra.Command {
	var span string
	command := &cobra.Command{
		Use:   "metrics <instance>",
		Short: "Show how an instance has been doing",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if !apiclient.GetInstanceMetricsParamsRange(span).Valid() {
				return &usageError{reason: fmt.Sprintf("--range: unknown range %q: use 1h, 6h, 24h or 7d", span)}
			}
			return showMetrics(command.Context(), a, arguments[0], apiclient.GetInstanceMetricsParamsRange(span))
		},
	}
	command.Flags().StringVar(&span, "range", "1h", "how far to look back: 1h, 6h, 24h or 7d")
	completeWith(command, "range", "1h", "6h", "24h", "7d")
	return command
}

func showMetrics(ctx context.Context, a *app, reference string, span apiclient.GetInstanceMetricsParamsRange) error {
	client, err := a.portal()
	if err != nil {
		return err
	}
	instance, err := findInstance(ctx, client, reference)
	if err != nil {
		return err
	}
	metrics, err := portal.Read[apiclient.InstanceMetrics](
		client.GetInstanceMetrics(ctx, instance.Value.ID, &apiclient.GetInstanceMetricsParams{Range: &span}))
	if err != nil {
		return err
	}
	return a.print(metrics.Raw, func(printer *output.Printer) { describeMetrics(printer, metrics.Value) })
}

// metric is one line of the table.
type metric struct {
	name   string
	values apiclient.MetricSeries
	// peaks are the highest values within each step, for metrics where the Portal has them.
	peaks  apiclient.MetricSeries
	format func(float64) string
}

func describeMetrics(printer *output.Printer, metrics apiclient.InstanceMetrics) {
	perSecond := func(format func(float64) string) func(float64) string {
		return func(value float64) string { return format(value) + "/s" }
	}
	series := metrics.Series
	lines := []metric{
		{"reachable", series.Reachable, nil, output.Percent},
		{"memory used by data", series.UsedMemoryBytes, series.UsedMemoryBytesMax, output.Bytes},
		{"memory used by the process", series.RssBytes, nil, output.Bytes},
		{"memory limit for data", series.MaxMemoryBytes, nil, output.Bytes},
		{"memory fragmentation", series.MemFragmentationRatio, nil, output.Decimal},
		{"CPU cores", series.CPUCoresUsed, nil, output.Decimal},
		{"operations", series.OpsPerSec, nil, perSecond(output.Decimal)},
		{"hit rate", series.HitRate, nil, output.Percent},
		{"keys", series.Keys, nil, output.Decimal},
		{"evicted keys", series.EvictedKeysPerSec, nil, perSecond(output.Decimal)},
		{"expired keys", series.ExpiredKeysPerSec, nil, perSecond(output.Decimal)},
		{"clients", series.ConnectedClients, series.ConnectedClientsMax, output.Decimal},
		{"blocked clients", series.BlockedClients, nil, output.Decimal},
		{"rejected connections", series.RejectedConnectionsPerSec, nil, perSecond(output.Decimal)},
		{"network in", series.NetInputBytesPerSec, nil, perSecond(output.Bytes)},
		{"network out", series.NetOutputBytesPerSec, nil, perSecond(output.Bytes)},
		{"replicas", series.ConnectedReplicas, nil, output.Decimal},
		{"replication lag", series.MaxReplicationLagBytes, series.MaxReplicationLagBytesMax, output.Bytes},
	}
	rows := make([][]output.Cell, len(lines))
	for i, line := range lines {
		rows[i] = line.row()
	}
	printer.Line(output.Time(&metrics.From) + " to " + output.Time(&metrics.To))
	printer.Title("Metrics")
	columns := output.Columns("METRIC", "LATEST", "MINIMUM", "AVERAGE", "MAXIMUM")
	for i := 1; i < len(columns); i++ {
		columns[i].IsNumber = true
	}
	printer.Table(columns, rows)
}

func (m metric) row() []output.Cell {
	latest, lowest, highest, sum, count := 0.0, math.Inf(1), math.Inf(-1), 0.0, 0
	for _, value := range m.values {
		if value == nil { // Nothing is known about this step.
			continue
		}
		latest, lowest, highest = *value, min(lowest, *value), max(highest, *value)
		sum += *value
		count++
	}
	row := []output.Cell{output.Text(m.name)}
	if count == 0 {
		return append(row, output.OrDash(""), output.OrDash(""), output.OrDash(""), output.OrDash(""))
	}
	for _, peak := range m.peaks {
		if peak != nil {
			highest = max(highest, *peak)
		}
	}
	for _, value := range []float64{latest, lowest, sum / float64(count), highest} {
		row = append(row, output.Text(m.format(value)))
	}
	return row
}

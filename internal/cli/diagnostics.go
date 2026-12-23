package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
)

// describeDiagnostic writes what a diagnostic has found.
func describeDiagnostic(printer *output.Printer, result apiclient.OperationResult) {
	const unknown = "This version of nanaki does not understand the result. Use -o json to see it."
	diagnostic, err := result.AsDiagnosticResult()
	if err != nil {
		printer.Line(unknown)
		return
	}
	found, err := diagnostic.ValueByDiscriminator()
	if err != nil {
		printer.Line(unknown)
		return
	}
	switch found := found.(type) {
	case apiclient.InfoDiagnostic:
		printer.Block(found.Data.Raw)
	case apiclient.SlowlogDiagnostic:
		describeSlowlog(printer, found)
	case apiclient.LatencyDiagnostic:
		describeLatency(printer, found)
	case apiclient.MemoryStatsDiagnostic:
		describeMemoryStats(printer, diagnostic)
	case apiclient.MemoryDoctorDiagnostic:
		printer.Block(found.Data.Report)
	case apiclient.ClientListDiagnostic:
		describeClients(printer, found)
	case apiclient.ConfigDiagnostic:
		describeMap(printer, found.Data.Config)
	case apiclient.SentinelDiagnostic:
		describeSentinel(printer, found)
	case apiclient.PingDiagnostic:
		describePing(printer, found)
	case apiclient.EventsDiagnostic:
		describeEvents(printer, found)
	case apiclient.LogsDiagnostic:
		if found.Data.Truncated {
			printer.Line("(There is more, which is too long to be shown.)")
		}
		for _, line := range found.Data.Lines {
			printer.Line(line)
		}
	default:
		printer.Line(unknown)
	}
}

func describeSlowlog(printer *output.Printer, found apiclient.SlowlogDiagnostic) {
	printer.Line(fmt.Sprintf("%s in the log, %d shown", output.Count(found.Data.Length, "slow command"), len(found.Data.Entries)))
	if len(found.Data.Entries) == 0 {
		return
	}
	rows := make([][]output.Cell, len(found.Data.Entries))
	for i, entry := range found.Data.Entries {
		rows[i] = []output.Cell{
			output.Text(output.Time(&entry.Timestamp)), output.Text(milliseconds(entry.DurationMicros)),
			output.OrDash(entry.ClientAddr), output.OrDash(entry.ClientName), output.Text(strings.Join(entry.Command, " ")),
		}
	}
	columns := output.Columns("TIME", "DURATION", "CLIENT", "CLIENT NAME", "COMMAND")
	columns[1].IsNumber = true
	printer.Table(columns, rows)
}

func milliseconds(micros int64) string {
	return output.Decimal(float64(micros)/float64(time.Millisecond/time.Microsecond)) + " ms"
}

func describeLatency(printer *output.Printer, found apiclient.LatencyDiagnostic) {
	if len(found.Data.Latest) == 0 {
		printer.Line("Redis has recorded nothing.")
	} else {
		rows := make([][]output.Cell, len(found.Data.Latest))
		for i, event := range found.Data.Latest {
			rows[i] = []output.Cell{
				output.Text(event.Event), output.Text(output.Time(&event.Timestamp)), output.Number(event.LatestMs), output.Number(event.MaxMs),
			}
		}
		columns := output.Columns("EVENT", "LAST SEEN", "LATEST MS", "LONGEST MS")
		columns[2].IsNumber, columns[3].IsNumber = true, true
		printer.Table(columns, rows)
	}
	if history := found.Data.History; history != nil {
		rows := make([][]output.Cell, len(*history))
		for i, entry := range *history {
			rows[i] = []output.Cell{output.Text(output.Time(&entry.Timestamp)), output.Number(entry.Ms)}
		}
		printer.Title("History")
		columns := output.Columns("TIME", "MS")
		columns[1].IsNumber = true
		printer.Table(columns, rows)
	}
	printer.Title("Report")
	printer.Block(found.Data.Doctor)
}

// describeMemoryStats reads the numbers itself: they would lose digits as float64.
func describeMemoryStats(printer *output.Printer, diagnostic apiclient.DiagnosticResult) {
	raw, err := diagnostic.MarshalJSON()
	var found struct {
		Data struct {
			Stats map[string]any `json:"stats"`
		} `json:"data"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err != nil || decoder.Decode(&found) != nil {
		printer.Line("The numbers cannot be read. Use -o json to see them.")
		return
	}
	flat := map[string]string{}
	flatten("", found.Data.Stats, flat)
	describeMap(printer, flat)
}

// flatten writes nested values under names such as "db.0.overhead".
func flatten(prefix string, values map[string]any, into map[string]string) {
	for key, value := range values {
		if nested, isNested := value.(map[string]any); isNested {
			flatten(prefix+key+".", nested, into)
		} else {
			into[prefix+key] = valueOf(value)
		}
	}
}

func describeClients(printer *output.Printer, found apiclient.ClientListDiagnostic) {
	clients := found.Data.Clients
	printer.Line(fmt.Sprintf("%s connected, %d shown", output.Count(int64(found.Data.Total), "client"), len(clients)))
	if len(clients) == 0 {
		return
	}
	rows := make([][]output.Cell, len(clients))
	for i, client := range clients {
		rows[i] = []output.Cell{
			output.Text(client.Addr), output.OrDash(client.Name), output.Text(seconds(client.AgeSeconds)), output.Text(seconds(client.IdleSeconds)),
			output.Number(client.DB), output.OrDash(client.Cmd), output.OrDash(client.Flags),
		}
	}
	columns := output.Columns("ADDRESS", "NAME", "CONNECTED FOR", "IDLE FOR", "DB", "LAST COMMAND", "FLAGS")
	columns[2].IsNumber, columns[3].IsNumber, columns[4].IsNumber = true, true, true
	printer.Table(columns, rows)
}

func seconds(count int64) string {
	return output.Duration(time.Duration(count) * time.Second)
}

func describeSentinel(printer *output.Printer, found apiclient.SentinelDiagnostic) {
	verdict := output.Cell{Text: "a failover is possible", Tone: output.ToneGood}
	if !found.Data.QuorumOk {
		verdict = output.Cell{Text: "too few Sentinels for a failover", Tone: output.ToneBad}
	}
	master := found.Data.Master
	printer.Fields([]output.Field{
		{Label: "Quorum", Value: verdict},
		{Label: "Master", Value: output.Text(master["ip"] + ":" + master["port"])},
		{Label: "State", Value: output.OrDash(master["flags"])},
		{Label: "Sentinels needed", Value: output.OrDash(master["quorum"])},
	})
	describeServers(printer, "Replicas", found.Data.Replicas, []serverColumn{
		{"STATE", "flags"}, {"LINK", "master-link-status"}, {"OFFSET", "slave-repl-offset"},
	})
	describeServers(printer, "Other Sentinels", found.Data.Sentinels, []serverColumn{
		{"STATE", "flags"}, {"LAST ANSWER MS AGO", "last-ok-ping-reply"},
	})
}

// serverColumn is a property of a server, as a Sentinel calls it.
type serverColumn struct {
	header, property string
}

// describeServers writes a table of what a Sentinel knows about others.
func describeServers(printer *output.Printer, title string, servers []map[string]string, properties []serverColumn) {
	if len(servers) == 0 {
		return
	}
	columns := output.Columns("ADDRESS")
	for _, property := range properties {
		columns = append(columns, output.Column{Header: property.header})
	}
	rows := make([][]output.Cell, len(servers))
	for i, server := range servers {
		rows[i] = []output.Cell{output.Text(server["ip"] + ":" + server["port"])}
		for _, property := range properties {
			rows[i] = append(rows[i], output.OrDash(server[property.property]))
		}
	}
	printer.Title(title)
	printer.Table(columns, rows)
}

func describePing(printer *output.Printer, found apiclient.PingDiagnostic) {
	rows := make([][]output.Cell, len(found.Data.Pods))
	for i, pod := range found.Data.Pods {
		state, latency := output.Cell{Text: "answers", Tone: output.ToneGood}, "-"
		if !pod.Reachable {
			state = output.Cell{Text: "does not answer", Tone: output.ToneBad}
		}
		if pod.LatencyMicros != nil {
			latency = milliseconds(*pod.LatencyMicros)
		}
		rows[i] = []output.Cell{output.Text(pod.Pod), output.OrDash(pod.Role), state, output.Text(latency)}
	}
	columns := output.Columns("POD", "ROLE", "STATE", "TIME")
	columns[3].IsNumber = true
	printer.Table(columns, rows)
}

func describeEvents(printer *output.Printer, found apiclient.EventsDiagnostic) {
	if len(found.Data.Events) == 0 {
		printer.Line("Kubernetes has reported nothing in the last hour.")
		return
	}
	rows := make([][]output.Cell, len(found.Data.Events))
	for i, event := range found.Data.Events {
		kind := output.Text(event.Type)
		if event.Type != "Normal" {
			kind.Tone = output.ToneWarn
		}
		rows[i] = []output.Cell{
			output.Text(output.Time(event.LastSeen)), kind, output.Text(event.Reason), output.Text(event.Object),
			output.Text(strconv.Itoa(event.Count)), output.Text(event.Message),
		}
	}
	columns := output.Columns("LAST SEEN", "TYPE", "REASON", "OBJECT", "COUNT", "MESSAGE")
	columns[4].IsNumber = true
	printer.Table(columns, rows)
}

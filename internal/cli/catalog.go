package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

func newEnvironmentCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "env", Aliases: []string{"environment"}, Short: "Show where instances can be provisioned"}
	command.AddCommand(&cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the environments and what is possible there",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			client, err := a.portal()
			if err != nil {
				return err
			}
			environments, err := portal.Read[apiclient.CatalogEnvironmentList](client.ListCatalogEnvironments(command.Context()))
			if err != nil {
				return err
			}
			if len(environments.Value.Items) == 0 {
				a.note("There are no environments yet.")
			}
			return a.print(environments.Raw, func(printer *output.Printer) { describeEnvironments(printer, environments.Value.Items) })
		},
	})
	return command
}

func describeEnvironments(printer *output.Printer, environments []apiclient.CatalogEnvironment) {
	if len(environments) == 0 {
		return
	}
	columns := output.Columns("ENVIRONMENT", "CHANGES", "TLS", "ENGINE", "MEMORY PER POD", "PODS", "SHARDS")
	var rows [][]output.Cell
	for _, environment := range environments {
		start := []output.Cell{
			output.Text(environment.Name), output.Text(string(environment.MergePolicy)), output.Text(yesNo(environment.TLSAvailable)),
		}
		dragonfly := environment.Dragonfly
		if redis := environment.Redis; redis.Enabled {
			rows = append(rows, append(start[:3:3], output.Text("redis"),
				memoryRange(redis.MinMemoryMb, redis.MaxMemoryMb, redis.MemoryStepMb), numbers(redis.AllowedReplicas), output.Text("-")))
		}
		if dragonfly.Enabled {
			rows = append(rows, append(start[:3:3], output.Text("dragonfly"),
				memoryRange(dragonfly.MinMemoryMb, dragonfly.MaxMemoryMb, dragonfly.MemoryStepMb), numbers(dragonfly.AllowedReplicas),
				output.Text("1 to "+strconv.Itoa(dragonfly.MaxShards))))
		}
	}
	printer.Table(columns, rows)
}

func memoryRange(from, to, step int) output.Cell {
	return output.Text(fmt.Sprintf("%s to %s in steps of %s", output.Memory(from), output.Memory(to), output.Memory(step)))
}

func numbers(values []int) output.Cell {
	texts := make([]string, len(values))
	for i, value := range values {
		texts[i] = strconv.Itoa(value)
	}
	return output.Text(strings.Join(texts, ", "))
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func newVersionCommand(a *app) *cobra.Command {
	command := &cobra.Command{
		Use: "version", Short: "Show which versions of Redis and Dragonfly there are",
		Long: "Show which versions of Redis and Dragonfly there are.\n\n\"nanaki --version\" shows the version of this program.",
	}
	var engine string
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the versions that can be chosen",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			wanted, err := parseEngine(engine)
			if err != nil {
				return err
			}
			client, err := a.portal()
			if err != nil {
				return err
			}
			versions, err := portal.Read[apiclient.CatalogVersionList](
				client.ListCatalogVersions(command.Context(), &apiclient.ListCatalogVersionsParams{Engine: wanted}))
			if err != nil {
				return err
			}
			if len(versions.Value.Items) == 0 {
				a.note("There are no versions.")
			}
			return a.print(versions.Raw, func(printer *output.Printer) { describeVersions(printer, versions.Value.Items) })
		},
	}
	addEngineFlag(list, &engine)
	command.AddCommand(list)
	return command
}

func describeVersions(printer *output.Printer, versions []apiclient.CatalogVersion) {
	if len(versions) == 0 {
		return
	}
	rows := make([][]output.Cell, len(versions))
	for i, version := range versions {
		isDefault := ""
		if version.IsDefault {
			isDefault = "default"
		}
		status := output.Cell{Text: string(version.Status), Tone: output.ToneGood}
		if version.Status != apiclient.VersionStatusActive {
			status.Tone = output.ToneWarn
		}
		rows[i] = []output.Cell{
			output.Text(string(version.Engine)), output.Text(version.Version), status, output.OrDash(isDefault), output.OrDash(version.Notes),
		}
	}
	printer.Table(output.Columns("ENGINE", "VERSION", "STATUS", "DEFAULT", "NOTES"), rows)
}

func addEngineFlag(command *cobra.Command, engine *string) {
	command.Flags().StringVar(engine, "engine", "", "only this engine: redis or dragonfly")
	completeWith(command, "engine", "redis", "dragonfly")
}

// parseEngine returns nil if no engine was named.
func parseEngine(text string) (*apiclient.Engine, error) {
	if text == "" {
		return nil, nil
	}
	engine := apiclient.Engine(text)
	if !engine.Valid() {
		return nil, &usageError{reason: fmt.Sprintf("unknown engine %q: use redis or dragonfly", text)}
	}
	return &engine, nil
}

// environmentID finds an environment by its name.
func environmentID(ctx context.Context, client *portal.Client, name string) (apiclient.ID, error) {
	environments, err := portal.Read[apiclient.CatalogEnvironmentList](client.ListCatalogEnvironments(ctx))
	if err != nil {
		return apiclient.ID{}, err
	}
	return findByName("environment", name, environments.Value.Items, func(environment apiclient.CatalogEnvironment) (string, apiclient.ID) {
		return environment.Name, environment.ID
	})
}

// teamID finds a team by its slug, among those that the user can see.
func teamID(ctx context.Context, client *portal.Client, slug string) (apiclient.ID, error) {
	teams, err := portal.Read[apiclient.TeamList](client.ListTeams(ctx))
	if err != nil {
		return apiclient.ID{}, err
	}
	return findByName("team", slug, teams.Value.Items, func(team apiclient.Team) (string, apiclient.ID) { return team.Slug, team.ID })
}

// costCenterID finds a cost center by its code.
func costCenterID(ctx context.Context, client *portal.Client, code string) (apiclient.ID, error) {
	costCenters, err := portal.Read[apiclient.CatalogCostCenterList](client.ListCatalogCostCenters(ctx))
	if err != nil {
		return apiclient.ID{}, err
	}
	return findByName("cost center", code, costCenters.Value.Items, func(costCenter apiclient.CostCenterRef) (string, apiclient.ID) {
		return costCenter.Code, costCenter.ID
	})
}

// findByName returns the ID of the item with a name. If there is none, the error says which
// there are.
func findByName[T any](kind, wanted string, items []T, describe func(T) (name string, id apiclient.ID)) (apiclient.ID, error) {
	const most = 20 // names in a message
	names := make([]string, 0, len(items))
	for _, item := range items {
		name, id := describe(item)
		if name == wanted {
			return id, nil
		}
		names = append(names, name)
	}
	reason := fmt.Sprintf("unknown %s %q", kind, wanted)
	switch {
	case len(names) > most:
		reason += ": there are " + strings.Join(names[:most], ", ") + " and more"
	case len(names) > 0:
		reason += ": there is " + strings.Join(names, ", ")
	}
	return apiclient.ID{}, &usageError{reason: reason}
}

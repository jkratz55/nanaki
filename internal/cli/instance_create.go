package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

// creation is what the flags of both engines say.
type creation struct {
	engine                              apiclient.Engine
	name, environment, team, costCenter string
	version, memory                     string
	replicas                            int
	tls                                 bool
	config                              []string
	reason                              string
	dragonfly                           dragonflyCreation
	waitFlags
}

// dragonflyCreation is what the flags say that only Dragonfly has.
type dragonflyCreation struct {
	shards                          int
	hasSnapshots                    bool
	cron                            string
	isCronSet                       bool
	snapshotStorage, tieringStorage string
}

func newInstanceCreateCommand(a *app) *cobra.Command {
	command := &cobra.Command{Use: "create", Short: "Provision an instance"}
	redis := &creation{engine: apiclient.EngineRedis}
	redisCommand := &cobra.Command{
		Use:   "redis",
		Short: "Provision Redis with Sentinel",
		Example: "  nanaki instance create redis --name orders-cache --env prod --team payments \\\n" +
			"    --cost-center CC-4411 --version 8.12.2 --memory 4Gi --replicas 3 --tls --wait",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error { return createInstance(command.Context(), a, *redis) },
	}
	redis.addFlags(redisCommand)

	dragonfly := &creation{engine: apiclient.EngineDragonfly}
	dragonflyCommand := &cobra.Command{
		Use:   "dragonfly",
		Short: "Provision Dragonfly",
		Example: "  nanaki instance create dragonfly --name sessions --env prod --team payments \\\n" +
			"    --cost-center CC-4411 --version 2.2.1 --memory 8Gi --replicas 2 --shards 4 --snapshot-cron \"0 */6 * * *\"",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			dragonfly.dragonfly.isCronSet = command.Flags().Changed("snapshot-cron")
			return createInstance(command.Context(), a, *dragonfly)
		},
	}
	dragonfly.addFlags(dragonflyCommand)
	dragonfly.addDragonflyFlags(dragonflyCommand)
	command.AddCommand(redisCommand, dragonflyCommand)
	return command
}

func (c *creation) addFlags(command *cobra.Command) {
	flags := command.Flags()
	flags.StringVar(&c.name, "name", "", "name of the instance, which cannot be changed later")
	flags.StringVar(&c.environment, "env", "", "environment, see \"nanaki env list\"")
	flags.StringVar(&c.team, "team", "", "identifier of the team that owns it, see \"nanaki whoami\"")
	flags.StringVar(&c.costCenter, "cost-center", "", "code of the cost center that pays for it")
	flags.StringVar(&c.version, "version", "", "version of the engine, see \"nanaki version list\"")
	flags.StringVar(&c.memory, "memory", "", "memory per pod, such as 4Gi or 512Mi")
	flags.IntVar(&c.replicas, "replicas", 0, "number of pods, including the master")
	flags.BoolVar(&c.tls, "tls", false, "encrypt connections")
	flags.StringArrayVar(&c.config, "config", nil, "setting of the engine, such as maxmemory-policy=allkeys-lru; can be repeated")
	flags.StringVar(&c.reason, "reason", "", "note for reviewers")
	c.add(command, "the instance is ready")
	require(command, "name", "env", "team", "cost-center", "version", "memory", "replicas")
}

func (c *creation) addDragonflyFlags(command *cobra.Command) {
	flags := command.Flags()
	flags.IntVar(&c.dragonfly.shards, "shards", 0, "number of threads per pod")
	flags.BoolVar(&c.dragonfly.hasSnapshots, "snapshots", false, "keep the data when all pods stop; cannot be added later")
	flags.StringVar(&c.dragonfly.cron, "snapshot-cron", "", "when to save as well, such as \"0 */6 * * *\"; implies --snapshots")
	flags.StringVar(&c.dragonfly.snapshotStorage, "snapshot-storage", "", "size of the volume for snapshots, such as 16Gi")
	flags.StringVar(&c.dragonfly.tieringStorage, "tiering-storage", "", "size of a volume for data that is hardly used, such as 64Gi")
	require(command, "shards")
}

// require makes flags mandatory.
func require(command *cobra.Command, names ...string) {
	for _, name := range names {
		// It fails only if there is no such flag, which the tests would notice.
		_ = command.MarkFlagRequired(name)
	}
}

func createInstance(ctx context.Context, a *app, wanted creation) error {
	request, err := wanted.request()
	if err != nil {
		return err
	}
	client, err := a.portal()
	if err != nil {
		return err
	}
	if request.EnvironmentID, err = environmentID(ctx, client, wanted.environment); err != nil {
		return err
	}
	if request.TeamID, err = teamID(ctx, client, wanted.team); err != nil {
		return err
	}
	if request.CostCenterID, err = costCenterID(ctx, client, wanted.costCenter); err != nil {
		return err
	}
	created, err := portal.Read[apiclient.InstanceChange](client.CreateInstance(ctx, request))
	if err != nil {
		return err
	}
	return finishChange(ctx, a, client, created, wanted.waitFlags)
}

// request returns what the flags say, without the IDs that only the Portal knows.
func (c *creation) request() (apiclient.CreateInstanceRequest, error) {
	request := apiclient.CreateInstanceRequest{
		Engine: c.engine, Name: c.name, Version: c.version, Replicas: c.replicas, TLS: &c.tls, Reason: pointerTo(c.reason),
	}
	var err error
	if request.MemoryMb, err = parseMemory(c.memory); err != nil {
		return request, err
	}
	config, err := parseSettings(c.config)
	if err != nil {
		return request, err
	}
	if len(config) > 0 {
		settings := apiclient.ConfigSettings(config)
		request.Config = &settings
	}
	if c.engine == apiclient.EngineDragonfly {
		request.Dragonfly, err = c.dragonfly.options()
	}
	return request, err
}

func (d *dragonflyCreation) options() (*apiclient.CreateDragonflyOptions, error) {
	options := &apiclient.CreateDragonflyOptions{Shards: d.shards}
	if d.hasSnapshots || d.isCronSet {
		options.Snapshot = &apiclient.CreateSnapshotOptions{Cron: d.cron}
	}
	if d.snapshotStorage != "" {
		if options.Snapshot == nil {
			return nil, &usageError{reason: "--snapshot-storage needs --snapshots or --snapshot-cron"}
		}
		gib, err := parseStorage("snapshot-storage", d.snapshotStorage)
		if err != nil {
			return nil, err
		}
		options.Snapshot.StorageGb = &gib
	}
	if d.tieringStorage != "" {
		gib, err := parseStorage("tiering-storage", d.tieringStorage)
		if err != nil {
			return nil, err
		}
		options.TieringStorageGb = &gib
	}
	return options, nil
}

// finishChange reports a change that the Portal has accepted, and waits for it if wanted.
func finishChange(
	ctx context.Context, a *app, client *portal.Client, accepted portal.Answer[apiclient.InstanceChange], flags waitFlags,
) error {
	noteWarnings(a, accepted.Value.Warnings)
	change := accepted.Value.ChangeRequest
	if change == nil {
		a.note("Nothing has changed: the instance is like this already.")
		return a.print(accepted.Raw, func(*output.Printer) {})
	}
	if !flags.wait {
		return printChangeID(a, accepted.Raw, *change)
	}
	a.note("Change request %s", change.ID)
	instance, err := newWaiter(a, client, flags).untilReady(ctx, *change)
	if err != nil {
		return err
	}
	return printInstance(a, instance)
}

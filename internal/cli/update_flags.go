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

// updateFlags is what somebody wants to change about an instance.
type updateFlags struct {
	version, memory  string
	replicas, shards int
	tls              bool
	config, unset    []string
	cron             string
	team, costCenter string
	reason           string

	isDowngradeAllowed, isOverwriting               bool
	isTLSChangeAcknowledged, isDataLossAcknowledged bool
	isAgreed                                        bool
	waitFlags

	isSet func(flag string) bool // whether the user has given a flag
}

// difference is a property that is going to change.
type difference struct {
	label, before, after string
}

// String describes the change.
func (d difference) String() string {
	return fmt.Sprintf("%s: %s -> %s", d.label, output.OrDash(d.before).Text, output.OrDash(d.after).Text)
}

func (f *updateFlags) addTo(command *cobra.Command) {
	flags := command.Flags()
	flags.StringVar(&f.version, "version", "", "version of the engine")
	flags.StringVar(&f.memory, "memory", "", "memory per pod, such as 4Gi or 512Mi")
	flags.IntVar(&f.replicas, "replicas", 0, "number of pods, including the master")
	flags.BoolVar(&f.tls, "tls", false, "encrypt connections: --tls=true or --tls=false")
	flags.StringArrayVar(&f.config, "config", nil, "setting to change, such as maxmemory-policy=allkeys-lru; can be repeated")
	flags.StringArrayVar(&f.unset, "unset-config", nil, "setting to remove; can be repeated")
	flags.IntVar(&f.shards, "shards", 0, "number of threads per pod (Dragonfly)")
	flags.StringVar(&f.cron, "snapshot-cron", "", "when to save a snapshot; \"\" pauses the schedule (Dragonfly)")
	flags.StringVar(&f.team, "team", "", "identifier of the team that owns it from now on")
	flags.StringVar(&f.costCenter, "cost-center", "", "code of the cost center that pays for it from now on")
	flags.StringVar(&f.reason, "reason", "", "note for reviewers")
	flags.BoolVar(&f.isDowngradeAllowed, "allow-downgrade", false, "allow an older version (platform administrators only)")
	flags.BoolVar(&f.isOverwriting, "overwrite-manual-edits", false, "replace what somebody has edited in the fleet repository")
	flags.BoolVar(&f.isTLSChangeAcknowledged, "acknowledge-tls-change", false, "clients have to change how they connect")
	flags.BoolVar(&f.isDataLossAcknowledged, "acknowledge-data-loss", false, "the data of an instance with one pod and no snapshots will be lost (Dragonfly)")
	addYesFlag(command, &f.isAgreed)
	f.add(command, "the instance is ready again")
}

func (f *updateFlags) isAnySet() bool {
	return slices.ContainsFunc([]string{
		"version", "memory", "replicas", "tls", "config", "unset-config", "shards", "snapshot-cron", "team", "cost-center", "overwrite-manual-edits",
	}, f.isSet)
}

// plan compares what is wanted with what is there. The request contains only what is going
// to change, and neither the team nor the cost center, because it needs their IDs.
func (f *updateFlags) plan(spec apiclient.InstanceSpec) (apiclient.UpdateInstanceRequest, []difference, error) {
	request := apiclient.UpdateInstanceRequest{
		Reason: pointerTo(f.reason), AllowDowngrade: pointerTo(f.isDowngradeAllowed),
		OverwriteManualEdits: pointerTo(f.isOverwriting), AcknowledgeTLSChange: pointerTo(f.isTLSChangeAcknowledged),
		AcknowledgeDataLoss: pointerTo(f.isDataLossAcknowledged),
	}
	var changes []difference
	change := func(flag, label, before, after string) bool {
		if !f.isSet(flag) || before == after {
			return false
		}
		changes = append(changes, difference{label, before, after})
		return true
	}
	if change("version", "version", spec.Version, f.version) {
		request.Version = &f.version
	}
	if f.isSet("memory") {
		memory, err := parseMemory(f.memory)
		if err != nil {
			return request, nil, err
		}
		if change("memory", "memory", output.Memory(spec.MemoryMb), output.Memory(memory)) {
			request.MemoryMb = &memory
		}
	}
	if change("replicas", "replicas", strconv.Itoa(spec.Replicas), strconv.Itoa(f.replicas)) {
		request.Replicas = &f.replicas
	}
	if change("tls", "tls", strconv.FormatBool(spec.TLS), strconv.FormatBool(f.tls)) {
		request.TLS = &f.tls
	}
	config, configChanges, err := f.planConfig(spec)
	if err != nil {
		return request, nil, err
	}
	request.Config, changes = config, append(changes, configChanges...)
	request.Dragonfly = f.planDragonfly(spec, change)
	change("team", "team", spec.Team, f.team)
	change("cost-center", "cost center", spec.CostCenter, f.costCenter)
	return request, changes, nil
}

// planConfig returns all settings as they are going to be, because the Portal replaces them
// as a whole, or nil if they stay as they are.
func (f *updateFlags) planConfig(spec apiclient.InstanceSpec) (*apiclient.ConfigSettings, []difference, error) {
	wanted, err := parseSettings(f.config)
	if err != nil {
		return nil, nil, err
	}
	before := map[string]string{}
	if spec.Config != nil {
		before = *spec.Config
	}
	after := maps.Clone(before)
	maps.Copy(after, wanted)
	for _, key := range f.unset {
		if _, isThere := before[key]; !isThere {
			return nil, nil, &usageError{reason: fmt.Sprintf("--unset-config: the instance has no setting %s", key)}
		}
		if _, isWanted := wanted[key]; isWanted {
			return nil, nil, &usageError{reason: fmt.Sprintf("%s cannot be set and removed at the same time", key)}
		}
		delete(after, key)
	}
	if maps.Equal(before, after) {
		return nil, nil, nil
	}
	keys := maps.Clone(before)
	maps.Copy(keys, after)
	var changes []difference
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		_, isOld := before[key]
		_, isNew := after[key]
		if isOld != isNew || before[key] != after[key] { // The value may be empty.
			changes = append(changes, difference{key, before[key], after[key]})
		}
	}
	settings := apiclient.ConfigSettings(after)
	return &settings, changes, nil
}

// planDragonfly returns nil if nothing changes that only Dragonfly has.
func (f *updateFlags) planDragonfly(
	spec apiclient.InstanceSpec, change func(flag, label, before, after string) bool,
) *apiclient.UpdateDragonflyOptions {
	var options apiclient.UpdateDragonflyOptions
	shards, cron := "", ""
	if spec.Dragonfly != nil {
		shards = strconv.Itoa(spec.Dragonfly.Shards)
		if spec.Dragonfly.Snapshot != nil {
			cron = spec.Dragonfly.Snapshot.Cron
		}
	}
	if change("shards", "shards", shards, strconv.Itoa(f.shards)) {
		options.Shards = &f.shards
	}
	if change("snapshot-cron", "snapshot schedule", cron, f.cron) {
		options.SnapshotCron = &f.cron
	}
	return pointerTo(options)
}

// missingAcknowledgement returns the flag that a consequence needs and that was not given.
func (f *updateFlags) missingAcknowledgement(consequence apiclient.ConsequenceCode) string {
	switch {
	case consequence == apiclient.ConsequenceCodeTLSProtocolChange && !f.isTLSChangeAcknowledged:
		return "--acknowledge-tls-change"
	case consequence == apiclient.ConsequenceCodeManualEditsOverwritten && !f.isOverwriting:
		return "--overwrite-manual-edits"
	case consequence == apiclient.ConsequenceCodeDataLoss && !f.isDataLossAcknowledged:
		return "--acknowledge-data-loss"
	default:
		return ""
	}
}

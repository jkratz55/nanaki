package instances

import (
	"maps"
	"net"
	"slices"
	"strconv"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

const (
	defaultClusterDomain = "cluster.local"
	millisPerCPU         = 1000
	// Dragonfly takes this share of the container's memory for itself.
	dragonflyMemoryPercent = 80
)

// Derived is what a spec amounts to (SPEC §14.4). Sizes are per pod.
type Derived struct {
	CPUMillis          int
	MemoryMb           int
	MaxMemoryMb        int // for data
	StorageGb          *int
	TieringStorageGb   *int
	Pods               int
	ProxyPods          int
	VCPUs              int // of the Dragonfly licence
	MergePolicy        instancespec.MergePolicy
	Namespace          string
	KeyVaultSecretName *string
	Primary            string  // host:port
	ReadOnly           *string // host:port
}

// derive works out what a spec amounts to. It returns nil if the spec lacks the options of
// its engine.
func derive(spec instancespec.InstanceSpec, settings instancespec.EnvironmentSettings) *Derived {
	derived := &Derived{
		MemoryMb: spec.MemoryMb, Pods: spec.Replicas, MergePolicy: settings.MergePolicy, Namespace: settings.ForEngine(spec.Engine).Namespace,
	}
	if settings.KeyVault != nil {
		derived.KeyVaultSecretName = new(settings.KeyVault.SecretNamePrefix + spec.Name)
	}
	domain := defaultClusterDomain
	if settings.TLS != nil && settings.TLS.ClusterDomain != "" {
		domain = settings.TLS.ClusterDomain
	}
	address := func(service string, port int) string {
		return net.JoinHostPort(naming.ServiceHost(service, derived.Namespace, domain), strconv.Itoa(port))
	}
	switch {
	case spec.Engine == instancespec.EngineRedis && spec.Redis != nil:
		derived.CPUMillis, derived.ProxyPods = settings.Redis.CPURequestMillis, settings.Redis.ProxyReplicas
		derived.MaxMemoryMb = instancespec.RedisMaxMemoryMb(spec.MemoryMb, settings.Redis.MaxMemoryPercent)
		derived.StorageGb = &spec.Redis.StorageGb
		derived.Primary = address(naming.RedisProxy(spec.Name), naming.PortPrimary)
		derived.ReadOnly = new(address(naming.RedisProxy(spec.Name), naming.PortReadOnly))
	case spec.Engine == instancespec.EngineDragonfly && spec.Dragonfly != nil:
		derived.CPUMillis = spec.Dragonfly.Shards * millisPerCPU
		derived.VCPUs = instancespec.DragonflyVCPUs(spec.Dragonfly.Shards, spec.Replicas)
		derived.MaxMemoryMb = spec.MemoryMb * dragonflyMemoryPercent / 100
		derived.Primary = address(spec.Name, naming.PortPrimary)
		if snapshot := spec.Dragonfly.Snapshot; snapshot != nil {
			derived.StorageGb = &snapshot.StorageGb
		}
		if tiering := spec.Dragonfly.Tiering; tiering != nil {
			derived.TieringStorageGb = &tiering.StorageGb
		}
	default:
		return nil
	}
	return derived
}

// Consequence is something that a change brings about and that people should know before
// they submit it.
type Consequence struct {
	Code    string
	Message string
}

const consequenceDataLoss = "data_loss"

// ConsequencesOf returns what follows from a change request that updates an instance. For the
// others, that is obvious.
func ConsequencesOf(change dbgen.ChangeRequest) []Consequence {
	if change.Type != TypeUpdate || change.SpecBefore == nil || change.SpecAfter == nil {
		return []Consequence{}
	}
	isRenderedAgain := !change.OverwriteManualEdits && len(Compare(change.SpecBefore, change.SpecAfter)) == 0
	return consequences(*change.SpecBefore, *change.SpecAfter, change.OverwriteManualEdits, isRenderedAgain)
}

// losesData reports whether consequences say that data is lost.
func losesData(consequences []Consequence) bool {
	return slices.ContainsFunc(consequences, func(c Consequence) bool { return c.Code == consequenceDataLoss })
}

// consequences returns what follows from changing before to after (SPEC §6.7). isEdited is
// whether manual edits are overwritten, and isRenderedAgain whether the manifests are written
// anew in any case.
func consequences(before, after instancespec.InstanceSpec, isEdited, isRenderedAgain bool) []Consequence {
	found := []Consequence{}
	add := func(applies bool, code, message string) {
		if applies {
			found = append(found, Consequence{Code: code, Message: message})
		}
	}
	isRedis := before.Engine == instancespec.EngineRedis
	replaced := before.Version != after.Version || before.MemoryMb != after.MemoryMb || !maps.Equal(before.Config, after.Config)
	if isRedis {
		// All pods know how many Sentinels there are. TLS is a matter of the proxy.
		replaced = replaced || before.Replicas != after.Replicas
	} else {
		replaced = replaced || before.TLS != after.TLS || dragonflySettings(before) != dragonflySettings(after)
	}
	ownership := before.Team != after.Team || before.CostCenter != after.CostCenter
	add(replaced, "rolling_restart", "Pods will be replaced one at a time.")
	add(ownership, "ownership_restart",
		"Pods will be replaced one at a time, because their labels name the team and the cost center.")
	hasOnePod := min(before.Replicas, after.Replicas) == 1
	add((replaced || ownership) && hasOnePod, "downtime_single_replica",
		"There is only one pod. The instance is unavailable while it is replaced.")
	if hasOnePod && before.Dragonfly != nil && before.Dragonfly.Snapshot == nil {
		add(replaced || ownership, consequenceDataLoss,
			"All data of the instance will be lost: only the memory of its one pod has it, and there are no snapshots.")
		add(!replaced && !ownership && (isEdited || isRenderedAgain), consequenceDataLoss,
			"All data of the instance will be lost if its pod is replaced: only the memory of its one pod has it, and there are no snapshots.")
	}
	if isRedis && before.Redis != nil && after.Redis != nil && before.Redis.StorageGb != after.Redis.StorageGb {
		add(true, "storage_expansion", "Storage will be expanded from "+strconv.Itoa(before.Redis.StorageGb)+" GiB to "+
			strconv.Itoa(after.Redis.StorageGb)+" GiB per pod. It cannot be reduced again.")
	}
	add(!before.TLS && after.TLS, "tls_protocol_change", "Clients must connect with TLS from then on.")
	add(before.TLS && !after.TLS, "tls_protocol_change", "Clients must connect without TLS from then on.")
	add(isEdited, "manual_edits_overwritten", "What was edited in the fleet repository by hand will be overwritten.")
	add(isRenderedAgain, "settings_applied",
		"The current settings of the environment will be applied. Depending on what has changed in them, pods are replaced.")
	return found
}

// dragonflySettings returns what Dragonfly learns when it starts, and may change.
func dragonflySettings(spec instancespec.InstanceSpec) (settings struct {
	shards int
	cron   string
}) {
	if options := spec.Dragonfly; options != nil {
		settings.shards = options.Shards
		if options.Snapshot != nil {
			settings.cron = options.Snapshot.Cron
		}
	}
	return settings
}

package instances

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// NewInstance is a request for an instance. The IDs need not exist.
type NewInstance struct {
	Engine        instancespec.Engine
	Name          string
	EnvironmentID string
	TeamID        string
	CostCenterID  string
	Version       string
	MemoryMb      int
	Replicas      int
	TLS           bool
	Config        map[string]string
	Dragonfly     *NewDragonfly
	Reason        string // for the reviewers
}

// NewDragonfly are the options of a Dragonfly instance.
type NewDragonfly struct {
	Shards           int
	Snapshot         *NewSnapshot // nil for no snapshot volume
	TieringStorageGb *int         // nil for no tiering
}

// NewSnapshot is the snapshot volume of a Dragonfly instance.
type NewSnapshot struct {
	Cron      string
	StorageGb *int // nil for the default size
}

// spec returns what to provision, with everything that the request leaves to Nanaki. It
// need not be valid.
func (in NewInstance) spec(environment, team, costCenter string, settings instancespec.EnvironmentSettings) instancespec.InstanceSpec {
	spec := instancespec.InstanceSpec{
		SpecVersion: instancespec.CurrentSpecVersion, Engine: in.Engine, Name: in.Name, Environment: environment, Team: team,
		CostCenter: costCenter, Version: in.Version, MemoryMb: in.MemoryMb, Replicas: in.Replicas, TLS: in.TLS, Config: withoutEmpty(in.Config),
	}
	if in.Engine == instancespec.EngineRedis {
		spec.Redis = &instancespec.RedisOptions{
			StorageGb:        instancespec.RedisStorageGb(in.MemoryMb, settings.Redis.StorageFactor),
			StorageClassName: settings.Redis.StorageClassName,
		}
	}
	if in.Dragonfly == nil {
		return spec
	}
	spec.Dragonfly = &instancespec.DragonflyOptions{Shards: in.Dragonfly.Shards}
	if snapshot := in.Dragonfly.Snapshot; snapshot != nil {
		size := instancespec.DragonflySnapshotStorageGb(in.MemoryMb, settings.Dragonfly.SnapshotStorageFactor)
		if snapshot.StorageGb != nil {
			size = *snapshot.StorageGb
		}
		spec.Dragonfly.Snapshot = &instancespec.SnapshotOptions{
			Cron: snapshot.Cron, StorageGb: size, StorageClassName: settings.Dragonfly.StorageClassName,
		}
	}
	if size := in.Dragonfly.TieringStorageGb; size != nil {
		spec.Dragonfly.Tiering = &instancespec.TieringOptions{
			StorageGb: *size, StorageClassName: settings.Dragonfly.TieringStorageClassName,
		}
	}
	return spec
}

// withoutEmpty returns nil for a map without entries, as reading a spec does.
func withoutEmpty(config map[string]string) map[string]string {
	if len(config) == 0 {
		return nil
	}
	return config
}

// Change is a request to change an instance. What is nil stays as it is.
type Change struct {
	Version      *string
	MemoryMb     *int
	Replicas     *int
	TLS          *bool
	Config       *map[string]string // replaces all settings
	TeamID       *string
	CostCenterID *string
	Dragonfly    *DragonflyChange

	AllowDowngrade       bool // only for administrators; the caller checks that
	OverwriteManualEdits bool
	AcknowledgeTLSChange bool
	AcknowledgeDataLoss  bool
	RenderAgain          bool // even if nothing else changes; only for administrators, which the caller checks
	Reason               string
}

// DragonflyChange changes the options of a Dragonfly instance.
type DragonflyChange struct {
	Shards       *int
	SnapshotCron *string // "" pauses the schedule
}

// apply returns the spec after the change, and what cannot be applied at all. The team and
// the cost center are up to the caller.
func (in Change) apply(
	before instancespec.InstanceSpec, settings instancespec.EnvironmentSettings,
) (instancespec.InstanceSpec, []instancespec.FieldError) {
	after := before
	set(&after.Version, in.Version)
	set(&after.MemoryMb, in.MemoryMb)
	set(&after.Replicas, in.Replicas)
	set(&after.TLS, in.TLS)
	if in.Config != nil {
		after.Config = withoutEmpty(maps.Clone(*in.Config))
	}
	if before.Redis != nil && after.MemoryMb != before.MemoryMb {
		redis := *before.Redis
		redis.StorageGb = max(redis.StorageGb, instancespec.RedisStorageGb(after.MemoryMb, settings.Redis.StorageFactor))
		after.Redis = &redis
	}
	if in.Dragonfly == nil {
		return after, nil
	}
	if before.Dragonfly == nil {
		return after, []instancespec.FieldError{{
			Field: "dragonfly", Code: instancespec.CodeEngineOptionsMismatch, Message: "is only for Dragonfly instances",
		}}
	}
	options := *before.Dragonfly
	after.Dragonfly = &options
	set(&options.Shards, in.Dragonfly.Shards)
	if in.Dragonfly.SnapshotCron == nil {
		return after, nil
	}
	if options.Snapshot == nil {
		return after, []instancespec.FieldError{{
			Field: "dragonfly.snapshotCron", Code: instancespec.CodeImmutableField,
			Message: "needs a snapshot volume, which cannot be added later: recreate the instance instead",
		}}
	}
	snapshot := *options.Snapshot
	snapshot.Cron = *in.Dragonfly.SnapshotCron
	options.Snapshot = &snapshot
	return after, nil
}

// set applies wanted to target. If wanted is nil, target stays as it is.
func set[T any](target, wanted *T) {
	if wanted != nil {
		*target = *wanted
	}
}

// requestFields are the fields of requests that are called something else in a spec.
var requestFields = map[string]string{
	"team": "teamId", "costCenter": "costCenterId", "environment": "environmentId",
	"dragonfly.tiering": "dragonfly.tieringStorageGb", "dragonfly.tiering.storageGb": "dragonfly.tieringStorageGb",
}

// changeFields are those of a Change, in addition. The size of a snapshot volume is fixed,
// so it is the memory that is wrong if the two do not fit.
var changeFields = map[string]string{
	"dragonfly.snapshot.cron": "dragonfly.snapshotCron", "dragonfly.snapshot.storageGb": "memoryMb",
}

// inRequest makes problems of a spec point at the fields of the request that caused them.
func inRequest(problems []instancespec.FieldError, isChange bool) []instancespec.FieldError {
	for i, found := range problems {
		if name, known := requestFields[found.Field]; known {
			problems[i].Field = name
		}
		if name, known := changeFields[found.Field]; known && isChange {
			problems[i].Field = name
		}
	}
	return problems
}

// ETag identifies a version of a spec, for requests that are based on it.
func ETag(spec instancespec.InstanceSpec) (string, error) {
	document, err := instancespec.CanonicalJSON(spec)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(document)
	return `"` + hex.EncodeToString(sum[:]) + `"`, nil
}

// checkETag compares what a request is based on with the spec as it is.
func checkETag(etag string, spec instancespec.InstanceSpec) error {
	if etag == "" {
		return problem.New(problem.CodePreconditionRequired, "Send the header If-Match with the desiredSpecEtag of the instance.")
	}
	current, err := ETag(spec)
	if err != nil {
		return err
	}
	if etag != current {
		return problem.New(problem.CodePreconditionFailed, "The instance has changed in the meantime. Reload it and try again.")
	}
	return nil
}

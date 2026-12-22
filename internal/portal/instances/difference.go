package instances

import (
	"fmt"
	"maps"
	"slices"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
)

// Difference is a field in which two specs differ. A value is nil where there is none.
type Difference struct {
	Field    string // JSON path, such as "dragonfly.shards" or "config.timeout"
	From, To any
}

// Compare returns how after differs from before, in the order in which people think of the
// fields. Either may be nil: compared with nothing, every field is a difference.
func Compare(before, after *instancespec.InstanceSpec) []Difference {
	old, changed := fieldsOf(before), fieldsOf(after)
	var differences []Difference
	for _, field := range slices.Concat(changed, old) {
		isKnown := slices.ContainsFunc(differences, func(d Difference) bool { return d.Field == field.name })
		from, to := valueOf(old, field.name), valueOf(changed, field.name)
		if !isKnown && from != to {
			differences = append(differences, Difference{Field: field.name, From: from, To: to})
		}
	}
	return differences
}

// specField is a field of a spec with its value, which is comparable.
type specField struct {
	name  string
	value any
}

func valueOf(fields []specField, name string) any {
	for _, field := range fields {
		if field.name == name {
			return field.value
		}
	}
	return nil
}

func fieldsOf(spec *instancespec.InstanceSpec) []specField {
	if spec == nil {
		return nil
	}
	fields := []specField{
		{"engine", string(spec.Engine)}, {"name", spec.Name}, {"environment", spec.Environment}, {"team", spec.Team},
		{"costCenter", spec.CostCenter}, {"version", spec.Version}, {"memoryMb", spec.MemoryMb}, {"replicas", spec.Replicas},
		{"tls", spec.TLS},
	}
	if redis := spec.Redis; redis != nil {
		fields = append(fields, specField{"redis.storageGb", redis.StorageGb}, specField{"redis.storageClassName", redis.StorageClassName})
	}
	if dragonfly := spec.Dragonfly; dragonfly != nil {
		fields = append(fields, specField{"dragonfly.shards", dragonfly.Shards})
		if snapshot := dragonfly.Snapshot; snapshot != nil {
			fields = append(fields, specField{"dragonfly.snapshot.cron", snapshot.Cron},
				specField{"dragonfly.snapshot.storageGb", snapshot.StorageGb},
				specField{"dragonfly.snapshot.storageClassName", snapshot.StorageClassName})
		}
		if tiering := dragonfly.Tiering; tiering != nil {
			fields = append(fields, specField{"dragonfly.tiering.storageGb", tiering.StorageGb},
				specField{"dragonfly.tiering.storageClassName", tiering.StorageClassName})
		}
	}
	for _, key := range slices.Sorted(maps.Keys(spec.Config)) {
		fields = append(fields, specField{"config." + key, spec.Config[key]})
	}
	return fields
}

// detailsOf describes differences for the audit log.
func detailsOf(differences []Difference) []audit.Detail {
	details := make([]audit.Detail, len(differences))
	for i, d := range differences {
		if d.From == nil {
			details[i] = audit.Value(d.Field, fmt.Sprint(d.To))
			continue
		}
		after := ""
		if d.To != nil {
			after = fmt.Sprint(d.To)
		}
		details[i] = audit.Change(d.Field, fmt.Sprint(d.From), after)
	}
	return details
}

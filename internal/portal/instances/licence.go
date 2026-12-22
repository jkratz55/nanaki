package instances

import (
	"context"
	"fmt"

	"golang.org/x/mod/semver"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// firstLimitedVersion is the first Dragonfly version whose licence limits the vCPUs. It
// decides about versions that the catalog does not know.
const firstLimitedVersion = "v2.1.0"

// licence knows which Dragonfly versions count toward the limit of vCPUs (SPEC §13.10).
type licence map[string]bool

func readLicence(ctx context.Context, queries *dbgen.Queries) (licence, error) {
	versions, err := queries.ListVersions(ctx)
	if err != nil {
		return nil, err
	}
	counts := licence{}
	for _, version := range versions {
		if version.Engine == instancespec.EngineDragonfly {
			counts[version.Version] = version.CountsTowardVCPULimit
		}
	}
	return counts, nil
}

func (l licence) limits(version string) bool {
	if counts, known := l[version]; known {
		return counts
	}
	return semver.Compare("v"+version, firstLimitedVersion) >= 0
}

// vcpusOf returns what an instance with this spec takes. There may be no spec.
func (l licence) vcpusOf(spec *instancespec.InstanceSpec) int {
	if spec == nil || spec.Dragonfly == nil || !l.limits(spec.Version) {
		return 0
	}
	return instancespec.DragonflyVCPUs(spec.Dragonfly.Shards, spec.Replicas)
}

// added returns by how much a change can raise the total. One that lowers it does not make
// room for others until it is merged.
func (l licence) added(before, after *instancespec.InstanceSpec) int {
	return max(0, l.vcpusOf(after)-l.vcpusOf(before))
}

// checkLicence returns what to tell people if a change takes more vCPUs than the licence
// allows, and otherwise "". The total includes what other change requests are going to
// add, so whoever acts on the answer needs the lock of LockDragonflyLicence.
func checkLicence(
	ctx context.Context, queries *dbgen.Queries, limits config.DragonflyConfig, before, after *instancespec.InstanceSpec,
) (string, error) {
	if limits.LicenseVCPULimit == 0 || after.Engine != instancespec.EngineDragonfly {
		return "", nil
	}
	counts, err := readLicence(ctx, queries)
	if err != nil {
		return "", err
	}
	more := counts.added(before, after)
	if more == 0 {
		return "", nil
	}
	total := 0
	running, err := queries.ListDragonflyUsage(ctx)
	if err != nil {
		return "", err
	}
	for _, instance := range running {
		if counts.limits(value(instance.Version)) {
			total += int(*instance.Vcpus)
		}
	}
	pending, err := queries.ListPendingDragonflyChanges(ctx)
	if err != nil {
		return "", err
	}
	for _, change := range pending {
		total += counts.added(change.SpecBefore, change.SpecAfter)
	}
	if total+more <= limits.LicenseVCPULimit {
		return "", nil
	}
	return fmt.Sprintf("The Dragonfly licence allows %d vCPUs in total. %d are in use or requested, and this adds %d.",
		limits.LicenseVCPULimit, total, more), nil
}

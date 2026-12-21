package instancespec

import (
	"strings"

	"github.com/robfig/cron/v3"
)

const (
	// minDragonflyMemoryPerShardMb is a limit of Dragonfly itself. It exits at
	// startup unless it has 256 MB for each thread, and it takes 80% of the
	// container's memory for itself.
	minDragonflyMemoryPerShardMb = 320
	// minTieringMbPerShard is likewise required at startup.
	minTieringMbPerShard = 256
	// snapshotVolumeTenths is the smallest snapshot volume, in tenths of the
	// instance's memory.
	snapshotVolumeTenths = 12
	// cronFields is the number of fields in a schedule Dragonfly understands.
	cronFields = 5
)

// cronParser accepts plain five-field schedules, without the library's
// "@daily"-style extensions, which Dragonfly does not know.
var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// checkDragonfly applies the rules for Dragonfly instances. Validate has made
// sure that the Dragonfly options are present.
func checkDragonfly(c *check, settings DragonflySettings) {
	options := *c.spec.Dragonfly
	checkShards(c, options.Shards, settings)
	if options.Snapshot != nil {
		checkSnapshot(c, *options.Snapshot)
	}
	if options.Tiering != nil {
		checkTiering(c, *options.Tiering, options.Shards, settings)
	}
	checkFixedVolumes(c, options)
}

// checkShards applies rules F2 and F3.
func checkShards(c *check, shards int, settings DragonflySettings) {
	shardsChanged := c.changed(func(s InstanceSpec) any { return dragonflyShards(s) })
	if shards < 1 || (shardsChanged && shards > settings.MaxShards) {
		c.add("dragonfly.shards", CodeShardsOutOfRange, "must be between 1 and %d", settings.MaxShards)
		return
	}
	perShard := minDragonflyMemoryPerShardMb
	if shardsChanged || c.changed(func(s InstanceSpec) any { return s.MemoryMb }) {
		perShard = max(perShard, settings.MinMemoryPerShardMb)
	}
	if needed := shards * perShard; c.spec.MemoryMb < needed {
		c.add("memoryMb", CodeMemoryTooSmallForShards, "must be at least %d MiB for %d shards", needed, shards)
	}
}

// checkSnapshot applies rules F4 and F5.
func checkSnapshot(c *check, snapshot SnapshotOptions) {
	if snapshot.Cron != "" && !isSchedule(snapshot.Cron) {
		c.add("dragonfly.snapshot.cron", CodeInvalidCron,
			"must be a schedule with five fields, such as \"0 */6 * * *\"")
	}
	// A snapshot that does not fit is a snapshot that silently does not happen,
	// so this applies to existing instances too.
	if snapshot.StorageGb*mibPerGiB*10 < c.spec.MemoryMb*snapshotVolumeTenths {
		c.add("dragonfly.snapshot.storageGb", CodeSnapshotVolumeTooSmall,
			"a volume of %d GiB is too small to hold snapshots of %d MiB of memory", snapshot.StorageGb, c.spec.MemoryMb)
	}
}

// isSchedule reports whether text is a schedule Dragonfly accepts. Counting the
// fields rules out the library's time zone prefix ("TZ=UTC 0 * * * *").
func isSchedule(text string) bool {
	if CheckConfigText(text) != nil || len(strings.Fields(text)) != cronFields {
		return false
	}
	_, err := cronParser.Parse(text)
	return err == nil
}

// checkTiering applies rule F6. An existing volume cannot be resized, so for an
// existing instance the only question is whether its shards still fit.
func checkTiering(c *check, tiering TieringOptions, shards int, settings DragonflySettings) {
	if c.existing != nil {
		if most := tiering.StorageGb * mibPerGiB / minTieringMbPerShard; shards > most {
			c.add("dragonfly.shards", CodeShardsOutOfRange,
				"must be at most %d with a tiering volume of %d GiB", most, tiering.StorageGb)
		}
		return
	}
	if !settings.TieringEnabled {
		c.add("dragonfly.tiering", CodeTieringNotAvailable, "SSD tiering is not available in this environment")
		return
	}
	// At least 1, and enough for every shard's file, rounded up to whole GiB.
	smallest := max(1, (shards*minTieringMbPerShard+mibPerGiB-1)/mibPerGiB)
	if tiering.StorageGb < smallest || tiering.StorageGb > settings.MaxTieringStorageGb {
		c.add("dragonfly.tiering.storageGb", CodeTieringStorageRange,
			"must be between %d and %d GiB", smallest, settings.MaxTieringStorageGb)
	}
}

// checkFixedVolumes applies rules U4 and U5. The operator ignores changes to an
// existing instance's volumes, so accepting one would have no effect.
func checkFixedVolumes(c *check, options DragonflyOptions) {
	if c.existing == nil || c.existing.Dragonfly == nil {
		return
	}
	before := *c.existing.Dragonfly
	if !sameSnapshotVolume(before.Snapshot, options.Snapshot) {
		c.add("dragonfly.snapshot", CodeImmutableField,
			"the snapshot volume cannot be added, removed or resized: recreate the instance instead")
	}
	if !sameTiering(before.Tiering, options.Tiering) {
		c.add("dragonfly.tiering", CodeImmutableField,
			"SSD tiering cannot be changed: recreate the instance instead")
	}
}

// sameSnapshotVolume compares everything about two snapshot volumes except the
// schedule, which may change.
func sameSnapshotVolume(a, b *SnapshotOptions) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.StorageGb == b.StorageGb && a.StorageClassName == b.StorageClassName
}

func sameTiering(a, b *TieringOptions) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// dragonflyShards returns the number of shards, or 0 for other engines.
func dragonflyShards(s InstanceSpec) int {
	if s.Dragonfly == nil {
		return 0
	}
	return s.Dragonfly.Shards
}

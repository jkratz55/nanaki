package instancespec

import "math"

const (
	mibPerGiB = 1024
	// tieringMemoryMultiple sizes the tiering volume the form suggests.
	tieringMemoryMultiple = 4.0
	// roundingTolerance absorbs floating-point error before rounding up. Without
	// it, 10240 MiB x 1.1 is a hair over 11 GiB and would become 12.
	roundingTolerance = 1e-9
)

// RedisMaxMemoryMb is the maxmemory given to Redis: a share of the container's
// memory, the rest being headroom for copy-on-write and replication buffers.
func RedisMaxMemoryMb(memoryMb, maxMemoryPercent int) int {
	return memoryMb * maxMemoryPercent / 100
}

// RedisStorageGb is the size of each Redis pod's data volume.
func RedisStorageGb(memoryMb int, storageFactor float64) int {
	return volumeGb(memoryMb, storageFactor)
}

// SentinelQuorum is the number of Sentinels that must agree the master is down.
func SentinelQuorum(replicas int) int {
	return replicas/2 + 1
}

// DragonflySnapshotStorageGb is the default size of a snapshot volume.
func DragonflySnapshotStorageGb(memoryMb int, snapshotStorageFactor float64) int {
	return volumeGb(memoryMb, snapshotStorageFactor)
}

// DragonflyTieringStorageGb is the tiering volume size suggested to the user.
func DragonflyTieringStorageGb(memoryMb int) int {
	return volumeGb(memoryMb, tieringMemoryMultiple)
}

// DragonflyVCPUs is what an instance contributes to the licence limit (D-29).
func DragonflyVCPUs(shards, replicas int) int {
	return shards * replicas
}

// volumeGb converts memory to a volume of factor times its size, in whole GiB,
// rounded up and at least 1.
func volumeGb(memoryMb int, factor float64) int {
	exact := float64(memoryMb) * factor / mibPerGiB
	return max(1, int(math.Ceil(exact-roundingTolerance)))
}

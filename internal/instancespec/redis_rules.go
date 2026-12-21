package instancespec

// minRedisReplicas is the smallest group in which Sentinel can still form a
// majority after losing a member.
const minRedisReplicas = 3

// isRedisReplicaCount reports whether Sentinel can work with this many pods. An
// even number adds a pod without tolerating another failure.
func isRedisReplicaCount(replicas int) bool {
	return replicas >= minRedisReplicas && replicas%2 == 1
}

// checkRedis applies rules R2 and R3. Validate has made sure that the Redis
// options are present.
func checkRedis(c *check, settings RedisSettings) {
	if !isRedisReplicaCount(c.spec.Replicas) && !c.reported("replicas") {
		c.add("replicas", CodeReplicasNotAllowed, "must be an odd number of at least %d", minRedisReplicas)
	}
	checkRedisVolume(c)

	options := *c.spec.Redis
	memoryChanged := c.changed(func(s InstanceSpec) any { return s.MemoryMb })
	storageChanged := c.changed(func(s InstanceSpec) any { return redisStorageGb(s) })
	// An admin raising the storage factor must not force existing instances to
	// grow their volumes before anything else about them can be changed.
	if needed := RedisStorageGb(c.spec.MemoryMb, settings.StorageFactor); (memoryChanged || storageChanged) &&
		options.StorageGb < needed && !c.reported("redis.storageGb") {
		c.add("redis.storageGb", CodeStorageTooSmall, "must be at least %d GiB for %d MiB of memory", needed, c.spec.MemoryMb)
	}
}

// checkRedisVolume applies rule U3: what cannot be done to an existing volume.
func checkRedisVolume(c *check) {
	if c.existing == nil || c.existing.Redis == nil {
		return
	}
	before, after := *c.existing.Redis, *c.spec.Redis
	if after.StorageGb < before.StorageGb {
		c.add("redis.storageGb", CodeStorageCannotShrink, "cannot be reduced from %d GiB: volumes can only grow", before.StorageGb)
	}
	if after.StorageClassName != before.StorageClassName {
		c.add("redis.storageClassName", CodeImmutableField, "cannot be changed after the instance is created")
	}
}

// redisStorageGb returns the size of the data volume, or 0 for other engines.
func redisStorageGb(s InstanceSpec) int {
	if s.Redis == nil {
		return 0
	}
	return s.Redis.StorageGb
}

// Package sentinel finds the master of a Redis instance and moves the role to
// another pod without losing writes (SPEC §8.7.3, §8.7.4).
//
// A single Sentinel, or Redis itself, can be wrong about who the master is while
// the network is partitioned. The package only trusts what a majority of the
// Sentinels and the servers themselves agree on.
package sentinel

// Package redisinstance reconciles RedisInstances: it renders the objects of an
// instance, applies them, and reports how the instance is doing (SPEC §8.4).
//
// A reconcile has two halves. Converging changes the cluster and may stop at any
// step, for example to wait for the password. Observing always runs, so that the
// status tells the truth about an instance that cannot be changed right now.
//
// Not implemented yet: replacing outdated pods and scaling down safely (WP-14),
// TLS (WP-15) and growing volumes (WP-16).
package redisinstance

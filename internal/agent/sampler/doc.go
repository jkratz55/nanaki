// Package sampler measures the instances of a cluster at regular intervals (SPEC §11.7).
//
// It asks every engine pod for INFO and makes one sample per instance of the answers. In
// passing it finds out which pods of a redis-ha release are masters, which nothing in
// Kubernetes says.
package sampler

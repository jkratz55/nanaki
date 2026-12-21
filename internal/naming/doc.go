// Package naming owns every name Nanaki gives to something in Kubernetes: which
// instance names are allowed, the object names derived from them, and the keys
// of labels and annotations (SPEC §6.2 and §6.3).
//
// All instances of an engine share one namespace, so names are a correctness
// concern: two instances must never derive the same object name. Components
// call this package instead of concatenating strings themselves.
//
// The package performs no lookups. Whether a name is already taken is decided by
// the Portal.
package naming

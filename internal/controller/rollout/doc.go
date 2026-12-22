// Package rollout replaces the Redis pods of an instance after their template has
// changed (SPEC §8.7).
//
// Kubernetes is told not to do so, because it would replace the master like any
// other pod, possibly several times. Here, the replicas come first, one at a
// time. Then an up-to-date replica takes over, and the old master comes last.
//
// Decide looks at the pods and names the one next thing to do. Manager does it.
// Nothing else is remembered between two steps, so the Controller may stop and
// start again at any time.
package rollout

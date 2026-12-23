// Package stack runs Nanaki for the end-to-end tests (SPEC §20.4): the Portal and devsync as
// processes, against the kind cluster, the identity provider and the database that
// "make e2e-up" has started. It also has what the tests look at the result with: users who are
// signed in, commands in the cluster, and connections to its pods.
//
// The entry point is Start.
package stack

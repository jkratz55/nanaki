// Package e2e tests Nanaki as a whole (SPEC §20.4): the Portal, the Controller and the Agent
// with real instances in a kind cluster. Run it with "make test-e2e". Without the stack that this
// starts, all tests are skipped.
//
// TestControlPlane needs the Portal for itself, because it replaces Portals and their
// database. Go runs tests in the order of the names of their files, and those that call Parallel
// only after all others. So everything else may begin alone, but then has to call Parallel.
package e2e

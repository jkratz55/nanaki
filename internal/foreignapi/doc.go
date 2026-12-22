// Package foreignapi describes the Kubernetes resources that Nanaki uses but
// other projects define: cert-manager's Certificate and the Dragonfly operator's
// Dragonfly (SPEC §5.2). HasKind finds out whether a cluster has them,
// and a CapabilityMonitor notices when that changes.
//
// The types contain only the fields Nanaki reads or writes. That avoids
// importing the other projects' Go modules, and tying Nanaki's dependencies to
// their release schedule. The price is a rule: never read such a resource into
// one of these types and write it back, because every field the type does not
// know would be lost. Change existing resources with a patch.
//
// The tests check the types against the projects' real CRDs, which are kept in
// test/fixtures/crds.
package foreignapi

// Package instancespec defines the desired state of a managed instance and the
// rules it must satisfy (SPEC §6).
//
// InstanceSpec is what the provisioning form produces, what the Portal stores,
// and what every manifest in the fleet repo carries as an annotation. Together
// with an environment's EnvironmentSettings and a VersionRef it fully determines
// that manifest. Validate is the only place where the rules are implemented, and
// the functions in sizing.go the only place where sizes are computed.
//
// The package is shared by several binaries. It performs no I/O and must not
// import any binary's internal packages; what it needs from the catalog comes in
// through the CatalogView interface.
package instancespec

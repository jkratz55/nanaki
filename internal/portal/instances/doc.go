// Package instances holds what the Portal knows about Redis and Dragonfly instances.
//
// A Recorder stores what the Agents report (SPEC §13.7.4), DeriveStatus works out how an
// instance is doing from that and from its change requests (SPEC §6.9).
//
// A Provisioner turns what people want into a new spec and a change request (SPEC §14.4),
// which the package gitops then carries out.
package instances

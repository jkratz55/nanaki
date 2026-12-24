// Package manifest turns an instance into its file in the fleet repository, and
// reads such files back (SPEC §9 and §10.2).
//
// Every file has a checksum, by which a file edited by hand is recognised, see
// IsUntouched. That still works for the files of an older release, although this
// one may write them in another way. Render is deterministic: the same inputs
// give the same bytes. That is how a consistent edit is recognised, see
// IsCanonical.
//
// The package does not validate. Pass it a spec that instancespec.Validate
// accepts and settings that instancespec.ValidateSettings accepts.
package manifest

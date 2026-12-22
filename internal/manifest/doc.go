// Package manifest turns an instance into its file in the fleet repository, and
// reads such files back (SPEC §9 and §10.2).
//
// Render is deterministic: the same inputs give the same bytes. That is how a
// file edited by hand is recognised, see IsCanonical. A change to what Render
// writes therefore makes every file written before look edited, until the
// Portal's next change of that instance.
//
// The package does not validate. Pass it a spec that instancespec.Validate
// accepts and settings that instancespec.ValidateSettings accepts.
package manifest

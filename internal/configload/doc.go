// Package configload loads the configuration of Nanaki's server binaries.
//
// Load overlays a YAML file and then environment variables on a struct of
// defaults, following the rules of SPEC §13.2, which are the same for the
// Portal, the Controller and the Agent:
//
//   - Later sources win: defaults, YAML file, environment.
//   - auth.oidc.clientSecret is NANAKI_AUTH__OIDC__CLIENTSECRET.
//   - A field of type secret.Value named x can also be set through xFile, the
//     path of a file holding the value.
//   - Unknown keys and unknown NANAKI_ variables are errors, because they are
//     nearly always typing mistakes.
//
// Configuration structs tag every field with its key: `koanf:"publicUrl"`. A
// nested struct without any such tag is treated as a foreign type (for example
// a Kubernetes API type) and decoded through its JSON representation.
//
// The package checks shape, not meaning. Required values and ranges are
// validated by the package that owns the configuration struct.
package configload

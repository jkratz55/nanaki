// Package credential reconciles InstanceCredentials: it generates the password
// of an instance and keeps it in a Secret (SPEC §8.9).
//
// The Secret is the source of truth. A running engine only knows the password it
// was started with, so a password that is lost cannot be replaced by generating
// another one. The package therefore never overwrites a password it cannot
// account for; it reports the problem and leaves it to a human.
//
// A rotation replaces the password of a running instance. Its rule is that the
// current password in the Secret is one that every running server accepts: pods
// may restart at any moment, and a Redis pod that its peers refuse takes itself for
// the only one and becomes a second master.
//
// The password is also published to Azure Key Vault if the credential says so. That
// is a copy for clients outside the cluster: nothing is ever read back from it, and
// no failure there holds up the instance.
package credential

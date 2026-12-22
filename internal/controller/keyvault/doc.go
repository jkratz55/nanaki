// Package keyvault writes instance passwords to Azure Key Vault and deletes them
// there (SPEC §8.9.4).
//
// The package makes one attempt per call and never waits for Azure to change its
// mind: a reconcile worker that sits here cannot serve other instances. Whoever
// calls it decides when to try again. What goes wrong is returned as a Failure,
// whose reason and message are fit for a condition that users read.
//
// Deleting is soft: Azure keeps the secret for the vault's retention period, and
// its name stays taken. Client.Set therefore restores a deleted secret before it
// can add a version to it.
package keyvault

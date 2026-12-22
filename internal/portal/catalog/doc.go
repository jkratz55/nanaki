// Package catalog manages what administrators define for everybody: cost centers,
// engine versions, the settings that users may change, clusters and environments
// (SPEC §13.5, §14.9).
//
// Every change is a function that takes the caller's transaction, writes the audit log
// in it, and returns a *problem.Error for what the user can put right. After any error
// the transaction must be rolled back. Reading needs no functions of its own; the
// queries of package dbgen do. Who may do what is for the caller to check (package
// authz).
package catalog

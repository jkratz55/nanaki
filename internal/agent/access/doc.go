// Package access knows how to connect to the pods of an instance, and asks them for
// their roles (SPEC §11.6).
//
// Passwords are read from the Kubernetes API whenever they are needed and are never
// kept. Connections go directly to the pods, without TLS.
package access

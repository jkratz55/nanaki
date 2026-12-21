// Package secret holds sensitive strings so that they cannot be printed by
// accident.
//
// A Value redacts itself in every formatting and encoding path: fmt verbs, zap
// fields, JSON and text encoders (SPEC §4.2.7 rule 9). The plaintext is only
// available through the explicit Reveal method, whose result must never be
// passed to a logger, an error or an audit entry.
//
// The package does not encrypt anything and does not wipe memory; it guards
// against disclosure by mistake, not against an attacker inside the process.
package secret

// Package tlssecret deletes private keys that nobody needs any more.
//
// cert-manager leaves the Secret of a Certificate behind when the Certificate is
// deleted. For a Dragonfly instance no reconciler of Nanaki is involved in that,
// because Argo CD deletes the Certificate (SPEC §8.10).
package tlssecret

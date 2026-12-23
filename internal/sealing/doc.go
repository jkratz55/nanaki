// Package sealing protects an instance's credentials on their way from the Agent to the
// replica of the Portal that has asked for them (SPEC D-27). They pass through the
// database, which must not be able to read them.
//
// The replica makes a KeyPair for each request and sends the public key along. The Agent
// seals the Credentials with it, and only the KeyPair opens them.
package sealing

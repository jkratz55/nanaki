// Package events tells the replicas of the Portal, and the browsers connected to
// them, that something has changed (SPEC §13.13).
//
// PostgreSQL carries the messages (LISTEN/NOTIFY). Publish and Notify send them; the
// Listener of every replica receives them and passes events to the Broker, which
// hands them to its subscribers.
//
// Messages say what changed, never what it changed to. They can get lost while a
// connection is down, so whoever receives them must also look for work by itself now
// and then.
package events

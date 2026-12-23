// Package operations has the Agents do things to instances: restart them, empty them and so
// on (SPEC §13.8).
//
// Create puts an operation into the database. The Tracker follows it from there: the hub
// claims what waits for a cluster, sends it to the Agent, and passes on what the Agent
// answers. An operation can therefore be created on one replica, sent by another, and
// answered through a third one.
//
// Commands and answers can get lost. What was not acknowledged is sent again, which is safe
// because an Agent runs no command twice. That is only true of one process, though: what may
// have begun in one that is gone has failed, and nobody knows how far it had come.
package operations

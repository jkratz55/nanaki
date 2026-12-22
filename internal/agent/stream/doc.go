// Package stream is the Agent's end of the connection to the Portal (SPEC §11.2).
//
// A Client keeps one stream open and connects again whenever it breaks. What the rest
// of the Agent has to say goes into the Outbox, which outlives the single stream. After
// every connection the Client first sends a snapshot of all instances, so that nothing
// that was missed matters.
//
// The package does not know what the messages mean. It carries them.
package stream

// Package commands carries out what the Portal asks for (SPEC §11.8).
//
// The Dispatcher receives commands, makes sure that none runs twice and that no two of them
// change an instance at the same time, and reports how they go. What a command does is up
// to its executor, of which there is one per file.
//
// The Portal may send a command again if it does not know whether it has arrived, so the
// Dispatcher remembers the results of the latest ones.
package commands

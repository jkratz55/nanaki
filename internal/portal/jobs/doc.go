// Package jobs runs the Portal's background work (SPEC §13.12).
//
// Every replica runs a Runner. A job marked as Singleton does its work on one replica
// at a time; the others skip their turn.
package jobs

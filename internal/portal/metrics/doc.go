// Package metrics keeps the samples that Agents take of the instances (SPEC §13.9).
//
// A Recorder stores them, Read condenses them for charts, and the job of Partitions makes
// room for new ones and throws old ones away.
package metrics

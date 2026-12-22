// Package volume grows the data volumes of a running instance (SPEC §8.8).
//
// A StatefulSet's volume size cannot be changed. So the volumes themselves are
// grown, and then the StatefulSet is deleted without its pods and created again
// with the new size. The pods keep running, and the new StatefulSet takes them
// over.
package volume

// Package cli implements the command line client nanaki (SPEC §16). It is a thin client over
// the Portal's API: it checks how a command was called, and leaves it to the Portal to say
// what is allowed and what makes sense.
//
// Run is the entry point. Each command has a function that returns it, such as
// newInstanceListCommand; what they share is in app. Results go to standard output, and
// everything else, such as questions and progress, to standard error, so that results can be
// passed on to other programs.
package cli

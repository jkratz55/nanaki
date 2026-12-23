// Package output writes the results of commands (SPEC §16.3): as aligned text for people, or
// as JSON or YAML exactly as the Portal has answered.
//
// Much of the text comes from elsewhere, such as the names of clients or the log of a pod.
// Whatever a terminal would take for a command is therefore made visible instead of being
// passed on.
//
// The entry point is Printer.
package output

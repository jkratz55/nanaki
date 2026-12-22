// Package gitops turns change requests into merged pull requests in the fleet
// repository, which is where the desired state of every instance lives (SPEC §13.6).
//
// So far it contains what it needs from a Git host: Repo and PullRequests. The packages
// below it implement them.
package gitops

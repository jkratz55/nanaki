// Package gitops turns change requests into merged pull requests in the fleet
// repository, which is where the desired state of every instance lives (SPEC §13.6).
//
// A Worker carries out change requests with the help of a Repo and of PullRequests, which
// the packages below this one implement. People take part through a Decision, or directly
// on the Git host.
package gitops

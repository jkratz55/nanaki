// Package gitrepo accesses the fleet repository with the Git protocol (SPEC §13.6.2).
//
// It keeps a clone without a worktree and writes commits straight into its object
// store. So there is no checkout that a crash could leave half done, files outside of
// what Nanaki edits cost nothing, and a symbolic link in the repository leads nowhere.
// The clone can be deleted at any time.
package gitrepo

// Package localprovider stands in for a Git host during development and in end-to-end
// tests: pull requests for a bare repository on this machine (SPEC §19.6). It needs the
// program git, which the Portal's image does not have.
package localprovider

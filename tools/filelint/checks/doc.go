// Package checks contains the analyzers run by filelint. Each enforces one rule
// of SPEC §4.3 and lives in the file named after it.
//
// The rules concern source files, so test files are looked up on disk rather
// than through the analysed package: "go vet" style drivers present a package's
// external tests as a separate package that does not include the code under test.
package checks

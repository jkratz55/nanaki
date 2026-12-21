// Command lintcheck verifies that .golangci.yml still rejects what SPEC §4.3
// says it must. A misspelt pattern in that file disables a rule without any
// error, so each rule has a fixture that breaks it on purpose.
//
// A fixture marks the lines that must be reported with a comment naming the
// linter:
//
//	zap.L().Info("x") // want forbidigo
//
// Usage:
//
//	go run ./tools/lintcheck -linter bin/tools/golangci-lint-v2.16.0
package main

import (
	"flag"
	"fmt"
	"os"
)

// fixtureRoot is relative to the repository root, where make runs the command.
// The fixtures are not kept under tools/, because .golangci.yml exempts that
// directory from some of the rules they test.
const fixtureRoot = "test/fixtures/lint/testdata"

func main() {
	linter := flag.String("linter", "golangci-lint", "path of the golangci-lint binary")
	flag.Parse()

	checker := Checker{Linter: *linter, Root: fixtureRoot}
	problems, err := checker.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "lintcheck:", err)
		os.Exit(1)
	}
	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, problem)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
}

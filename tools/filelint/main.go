// Command filelint enforces how Nanaki's Go code is divided into files: a
// type's methods live beside the type, and tests live beside the code they
// test (SPEC §4.2.1, §4.2.2 and §4.3).
//
// Usage:
//
//	go run ./tools/filelint ./...
package main

import (
	"golang.org/x/tools/go/analysis/multichecker"

	"github.com/jkratz55/nanaki/tools/filelint/checks"
)

func main() {
	multichecker.Main(checks.All()...)
}

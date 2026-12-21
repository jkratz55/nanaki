package checks

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestPackageDoc(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), PackageDoc,
		"pkgdoc/documented", "pkgdoc/missing", "pkgdoc/misplaced", "pkgdoc/directiveonly",
		"pkgdoc/command", "pkgdoc/baredcommand", "pkgdoc/generated", "pkgdoc/onlytests")
}

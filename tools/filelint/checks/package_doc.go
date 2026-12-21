package checks

import (
	"golang.org/x/tools/go/analysis"
)

const (
	// packageDocFile holds the package comment of a library package.
	packageDocFile = "doc.go"
	// commandDocFile holds the package comment of a command.
	commandDocFile = "main.go"
)

// PackageDoc reports packages without a package comment in the expected place:
// doc.go, or main.go for a command (SPEC §4.2.4). Packages made up entirely of
// tests or of generated files are exempt.
var PackageDoc = &analysis.Analyzer{
	Name: "pkgdoc",
	Doc:  "report packages without a package comment in doc.go",
	Run:  runPackageDoc,
}

func runPackageDoc(pass *analysis.Pass) (any, error) {
	want := packageDocFile
	if pass.Pkg.Name() == "main" {
		want = commandDocFile
	}
	var first *sourceFile
	for _, file := range handWrittenFiles(pass) {
		if file.isTest() {
			continue
		}
		// CommentGroup.Text leaves out directives, so "//go:build" alone does
		// not count as documentation.
		if file.name == want && file.syntax.Doc.Text() != "" {
			return nil, nil
		}
		if first == nil {
			first = &file
		}
	}
	if first != nil {
		pass.Reportf(first.syntax.Package, "package %s needs a package comment in %s", pass.Pkg.Name(), want)
	}
	return nil, nil
}

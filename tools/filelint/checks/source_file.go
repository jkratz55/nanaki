package checks

import (
	"go/ast"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// testSuffix ends the name of every Go test file.
const testSuffix = "_test.go"

// suiteDirs hold tests of several components together. Their files have no source file
// to correspond to.
var suiteDirs = []string{"/test/e2e/", "/test/integration/"}

// sourceFile is one hand-written file of the analysed package.
type sourceFile struct {
	syntax *ast.File
	path   string // as reported by the file set
	name   string // base name, such as "worker_test.go"
}

// handWrittenFiles returns the package's files, leaving out generated ones.
// Generated code follows its generator's layout and is not subject to the rules.
func handWrittenFiles(pass *analysis.Pass) []sourceFile {
	var files []sourceFile
	for _, syntax := range pass.Files {
		if ast.IsGenerated(syntax) {
			continue
		}
		path := pass.Fset.Position(syntax.Package).Filename
		files = append(files, sourceFile{syntax: syntax, path: path, name: filepath.Base(path)})
	}
	return files
}

// isTest reports whether the file is a test file.
func (f sourceFile) isTest() bool {
	return strings.HasSuffix(f.name, testSuffix)
}

// isSuite reports whether the file tests several components together.
func (f sourceFile) isSuite() bool {
	path := filepath.ToSlash(f.path)
	return slices.ContainsFunc(suiteDirs, func(directory string) bool { return strings.Contains(path, directory) })
}

// testedPath returns the path of the file that a test file corresponds to:
// worker.go for worker_test.go.
func (f sourceFile) testedPath() string {
	return strings.TrimSuffix(f.path, testSuffix) + ".go"
}

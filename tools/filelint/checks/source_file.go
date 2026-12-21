package checks

import (
	"go/ast"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// testSuffix ends the name of every Go test file.
const testSuffix = "_test.go"

// endToEndDir holds suites that exercise the running system. Their files have
// no source file to correspond to.
const endToEndDir = "/test/e2e/"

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

// isEndToEnd reports whether the file belongs to the end-to-end suites.
func (f sourceFile) isEndToEnd() bool {
	return strings.Contains(filepath.ToSlash(f.path), endToEndDir)
}

// testedPath returns the path of the file that a test file corresponds to:
// worker.go for worker_test.go.
func (f sourceFile) testedPath() string {
	return strings.TrimSuffix(f.path, testSuffix) + ".go"
}

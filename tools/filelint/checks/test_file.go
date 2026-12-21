package checks

import (
	"errors"
	"fmt"
	"go/ast"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/tools/go/analysis"
)

// packageTestMainFile is the one test file that may exist without a source file
// of the same name, provided it holds nothing but TestMain.
const packageTestMainFile = "main_test.go"

// TestFile reports test files that have no source file of the same name: tests
// for worker.go belong in worker_test.go and nowhere else (SPEC §4.2.2).
var TestFile = &analysis.Analyzer{
	Name: "testfile",
	Doc:  "report test files without a source file of the same name",
	Run:  runTestFile,
}

func runTestFile(pass *analysis.Pass) (any, error) {
	for _, file := range handWrittenFiles(pass) {
		if !file.isTest() || file.isEndToEnd() {
			continue
		}
		tested := file.testedPath()
		_, err := os.Stat(tested)
		switch {
		case err == nil:
			continue
		case !errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("look for the file %s tests: %w", file.name, err)
		case file.name != packageTestMainFile:
			pass.Reportf(file.syntax.Package, "%s tests nothing: there is no %s beside it", file.name, filepath.Base(tested))
		case !containsOnlyTestMain(file.syntax):
			pass.Reportf(file.syntax.Package, "%s may contain only TestMain, because there is no main.go beside it", file.name)
		}
	}
	return nil, nil
}

// containsOnlyTestMain reports whether TestMain is the only thing file declares
// apart from imports.
func containsOnlyTestMain(file *ast.File) bool {
	for _, decl := range file.Decls {
		switch typed := decl.(type) {
		case *ast.FuncDecl:
			if typed.Name.Name != "TestMain" {
				return false
			}
		case *ast.GenDecl:
			if len(typed.Specs) == 0 {
				continue
			}
			if _, isImport := typed.Specs[0].(*ast.ImportSpec); !isImport {
				return false
			}
		}
	}
	return true
}

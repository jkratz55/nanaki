package checks

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/analysis"
)

// TestName reports test functions that are not named after something declared in
// the file they test. TestWorker_RetriesOnConflict belongs in worker_test.go
// only if worker.go declares Worker or worker (SPEC §4.2.2).
//
// The name up to the first underscore must match a top-level identifier. The
// case of its first letter is ignored, so that unexported code can be tested.
var TestName = &analysis.Analyzer{
	Name: "testname",
	Doc:  "report tests that are not named after an identifier in the file they test",
	Run:  runTestName,
}

func runTestName(pass *analysis.Pass) (any, error) {
	for _, file := range handWrittenFiles(pass) {
		if !file.isTest() || file.isEndToEnd() {
			continue
		}
		declared, err := topLevelIdentifiers(file.testedPath())
		if errors.Is(err, fs.ErrNotExist) {
			continue // Reported by TestFile.
		}
		if err != nil {
			return nil, err
		}
		for _, decl := range file.syntax.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok || function.Recv != nil {
				continue
			}
			subject, isTest := testSubject(function.Name.Name)
			if isTest && !declared[lowerFirst(subject)] {
				pass.Reportf(function.Name.Pos(), "%s must be named after something declared in %s, but %q is not",
					function.Name.Name, filepath.Base(file.testedPath()), subject)
			}
		}
	}
	return nil, nil
}

// testSubject extracts what a test function claims to test: "Worker" for
// TestWorker_Retries. The second result is false for functions that "go test"
// does not run as tests, and for TestMain.
func testSubject(function string) (string, bool) {
	rest, ok := strings.CutPrefix(function, "Test")
	if !ok || function == "TestMain" {
		return "", false
	}
	if first, _ := utf8.DecodeRuneInString(rest); unicode.IsLower(first) {
		return "", false // For example "Testify".
	}
	subject, _, _ := strings.Cut(rest, "_")
	return subject, true
}

// topLevelIdentifiers returns the names declared at the top level of the Go
// file at path, with their first letter in lower case.
func topLevelIdentifiers(path string) (map[string]bool, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("read identifiers of the tested file: %w", err)
	}
	names := make(map[string]bool)
	add := func(name *ast.Ident) { names[lowerFirst(name.Name)] = true }
	for _, decl := range file.Decls {
		switch typed := decl.(type) {
		case *ast.FuncDecl:
			if typed.Recv == nil {
				add(typed.Name)
			}
		case *ast.GenDecl:
			for _, spec := range typed.Specs {
				addSpecNames(spec, add)
			}
		}
	}
	return names, nil
}

// addSpecNames passes every name that spec declares to add.
func addSpecNames(spec ast.Spec, add func(*ast.Ident)) {
	switch typed := spec.(type) {
	case *ast.TypeSpec:
		add(typed.Name)
	case *ast.ValueSpec:
		for _, name := range typed.Names {
			add(name)
		}
	}
}

// lowerFirst returns name with its first letter in lower case.
func lowerFirst(name string) string {
	first, size := utf8.DecodeRuneInString(name)
	if size == 0 {
		return name
	}
	return string(unicode.ToLower(first)) + name[size:]
}

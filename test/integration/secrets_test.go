package integration

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every type that holds a secret has a test that it does not show it (SPEC §17.3).
func TestSecrets_AreHiddenByEveryTypeThatHoldsThem(t *testing.T) {
	holders, tests := map[string][]string{}, map[string]string{}
	require.NoError(t, filepath.WalkDir("../../internal", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".go" || strings.Contains(path, "/testutil/") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		directory := filepath.Dir(path)
		for _, declaration := range file.Decls {
			if function, ok := declaration.(*ast.FuncDecl); ok && strings.HasSuffix(function.Name.Name, "_HidesSecrets") {
				tests[directory] += function.Name.Name + " "
			}
		}
		if !strings.HasSuffix(path, "_test.go") {
			holders[directory] = append(holders[directory], holdersIn(file)...)
		}
		return nil
	}))
	found := 0
	for directory, names := range holders {
		for _, name := range names {
			found++
			want := "Test" + strings.ToUpper(name[:1]) + name[1:] + "_HidesSecrets "
			if strings.HasSuffix(directory, "/portal/config") {
				want = "TestConfig_HidesSecrets " // The sections are tested together.
			}
			assert.Contains(t, tests[directory], want, directory)
		}
	}
	assert.Greater(t, found, 10)
}

// holdersIn returns the structs in a file that have a field with a secret.Value.
func holdersIn(file *ast.File) (names []string) {
	ast.Inspect(file, func(node ast.Node) bool {
		declared, ok := node.(*ast.TypeSpec)
		if !ok {
			return true
		}
		if structure, ok := declared.Type.(*ast.StructType); ok && hasSecret(structure.Fields) {
			names = append(names, declared.Name.Name)
		}
		return false
	})
	return names
}

func hasSecret(fields *ast.FieldList) bool {
	for _, field := range fields.List {
		found := false
		ast.Inspect(field.Type, func(node ast.Node) bool {
			if selector, ok := node.(*ast.SelectorExpr); ok && selector.Sel.Name == "Value" {
				from, ok := selector.X.(*ast.Ident)
				found = found || ok && from.Name == "secret"
			}
			_, isFunction := node.(*ast.FuncType)
			return !isFunction
		})
		if found {
			return true
		}
	}
	return false
}

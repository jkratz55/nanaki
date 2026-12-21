package checks

import (
	"go/ast"
	"go/types"
	"path/filepath"

	"golang.org/x/tools/go/analysis"
)

// MethodFile reports methods declared in a different file from their type, so
// that a reader finds everything a type can do in one place (SPEC §4.2.1).
//
// Methods in generated files are exempt: deep-copy methods, for example, are
// always generated into a file of their own. A hand-written method on a
// generated type is reported; wrap the type instead of extending it.
var MethodFile = &analysis.Analyzer{
	Name: "methodfile",
	Doc:  "report methods that are not in the same file as their type",
	Run:  runMethodFile,
}

func runMethodFile(pass *analysis.Pass) (any, error) {
	for _, file := range handWrittenFiles(pass) {
		for _, decl := range file.syntax.Decls {
			method, ok := decl.(*ast.FuncDecl)
			if !ok || method.Recv == nil {
				continue
			}
			receiver := receiverType(pass, method)
			if receiver == nil {
				continue
			}
			declaredIn := pass.Fset.Position(receiver.Pos()).Filename
			if declaredIn != file.path {
				pass.Reportf(method.Name.Pos(), "method %s.%s must be declared in %s, beside its type",
					receiver.Name(), method.Name.Name, filepath.Base(declaredIn))
			}
		}
	}
	return nil, nil
}

// receiverType returns the declaration of the type method belongs to, or nil if
// the code does not type-check.
func receiverType(pass *analysis.Pass, method *ast.FuncDecl) *types.TypeName {
	function, ok := pass.TypesInfo.Defs[method.Name].(*types.Func)
	if !ok {
		return nil
	}
	receiver := function.Signature().Recv().Type()
	if pointer, ok := receiver.(*types.Pointer); ok {
		receiver = pointer.Elem()
	}
	named, ok := types.Unalias(receiver).(*types.Named)
	if !ok {
		return nil
	}
	return named.Obj()
}

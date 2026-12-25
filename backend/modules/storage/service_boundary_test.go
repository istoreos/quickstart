package storage

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// Regression for the removed ownership violation, not an init-template test:
// application preparation must have no third-party hook installer to call.
func TestNoThirdPartyInitHookInstallers(t *testing.T) {
	for _, path := range []string{"dockerapp/config.go", "hostapp/native.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && (fn.Name.Name == "installGuard" || fn.Name.Name == "installGuards") {
				t.Errorf("third-party init hook installer remains: %s %s", path, fn.Name.Name)
			}
		}
	}
}

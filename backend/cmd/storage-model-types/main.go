// storage-model-types keeps only transport declarations from go-swagger output.
// Business validation remains in the existing domain services, as with the
// repository's original gen-models.py pipeline.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		panic("usage: storage-model-types GENERATED_MODELS_DIRECTORY")
	}
	files, err := filepath.Glob(filepath.Join(os.Args[1], "*.go"))
	if err != nil || len(files) == 0 {
		panic("missing swagger models")
	}
	sort.Strings(files)
	fset := token.NewFileSet()
	var declarations bytes.Buffer
	usesJSON := false
	for _, name := range files {
		file, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			panic(err)
		}
		for _, declaration := range file.Decls {
			decl, ok := declaration.(*ast.GenDecl)
			if !ok || decl.Tok != token.TYPE {
				continue
			}
			ast.Inspect(decl, func(node ast.Node) bool {
				if selector, ok := node.(*ast.SelectorExpr); ok {
					qualifier, ok := selector.X.(*ast.Ident)
					if !ok || qualifier.Name != "json" || selector.Sel.Name != "RawMessage" {
						panic("unexpected non-standard transport type")
					}
					usesJSON = true
				}
				return true
			})
			if err := printer.Fprint(&declarations, fset, decl); err != nil {
				panic(err)
			}
			declarations.WriteString("\n\n")
		}
	}
	var source strings.Builder
	source.WriteString("package models\n\n")
	if usesJSON {
		source.WriteString("import \"encoding/json\"\n\n")
	}
	source.Write(declarations.Bytes())
	result, err := format.Source([]byte(source.String()))
	if err != nil {
		panic(err)
	}
	fmt.Print(string(result))
}

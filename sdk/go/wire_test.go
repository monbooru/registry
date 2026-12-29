package monplug

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// The SDK has no dependency, so its copy of the code is held to the source
// of monwire, in the folder MONWIRE names or the checkout next to this one.
func TestTheCursorCodeIsMonwires(t *testing.T) {
	dir := os.Getenv("MONWIRE")
	if dir == "" {
		dir = filepath.Join("..", "..", "..", "monwire")
		if _, err := os.Stat(dir); err != nil {
			t.Skip("no monwire checkout next to this one, and MONWIRE is not set")
		}
	}
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, "plugin", "plugin.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	code := ""
	ast.Inspect(file, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok && spec.Names[0].Name == "CodeBadCursor" && len(spec.Values) == 1 {
			if lit, ok := spec.Values[0].(*ast.BasicLit); ok {
				code, _ = strconv.Unquote(lit.Value)
			}
		}
		return true
	})
	if code != codeBadCursor {
		t.Errorf("monwire's CodeBadCursor is %q, the SDK's %q", code, codeBadCursor)
	}
}

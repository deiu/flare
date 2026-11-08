package inventory

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestReasonsHoldEveryReasonConstant reads inventory.go and compares the
// string value of each constant named Reason... with Reasons, so a code that
// someone adds and forgets in the list is found here and not by an agent
// that gets bad_request for a real reason.
func TestReasonsHoldEveryReasonConstant(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "inventory.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range spec.Names {
			// A name with no value of its own (a typed constant list) has
			// nothing to read.
			if i >= len(spec.Values) {
				continue
			}
			lit, isLit := spec.Values[i].(*ast.BasicLit)
			if strings.HasPrefix(name.Name, "Reason") && isLit && lit.Kind == token.STRING {
				v, _ := strconv.Unquote(lit.Value)
				declared = append(declared, v)
			}
		}
		return true
	})
	if len(declared) == 0 {
		t.Fatal("found no Reason constant in inventory.go")
	}
	for _, v := range declared {
		if !slices.Contains(Reasons, v) {
			t.Errorf("the reason %q is not in Reasons", v)
		}
	}
	if len(Reasons) != len(declared) {
		t.Errorf("Reasons has %d codes and inventory.go declares %d", len(Reasons), len(declared))
	}
}

package orgscope

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// carry an `// orgscope:exempt <reason>` comment inside the method body.
var orgOwnedRepoFiles = []string{
	"../repository/catalog/modelrepo/provider_repository.go",
	"../repository/catalog/modelrepo/provider_model_repository.go",
	"../repository/catalog/modelrepo/model_catalog_repository.go",
}

const exemptMarker = "orgscope:exempt"

func TestOrgOwnedReposScopeEveryListRead(t *testing.T) {
	for _, file := range orgOwnedRepoFiles {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v (is orgOwnedRepoFiles stale?)", file, err)
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, file, src, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Body == nil {
				continue
			}
			if !callsMethod(fn.Body, "Find") {
				continue
			}
			body := string(src[fset.Position(fn.Pos()).Offset:fset.Position(fn.End()).Offset])
			if strings.Contains(body, exemptMarker) {
				continue
			}
			if strings.Contains(body, "orgscope") || strings.Contains(body, "organization_id") {
				continue
			}
			t.Errorf("%s: %s.%s runs a multi-row .Find without an org filter "+
				"(expected an organization_id predicate). Add the "+
				"active-org filter, or annotate the method with "+
				"`// orgscope:exempt <reason>` if the read is intentionally "+
				"cross-org or scoped by an already-org-scoped parent id.",
				file, receiverName(fn), fn.Name.Name)
		}
	}
}

func callsMethod(n ast.Node, method string) bool {
	found := false
	ast.Inspect(n, func(node ast.Node) bool {
		if found {
			return false
		}
		if call, ok := node.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel != nil && sel.Sel.Name == method {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func receiverName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	switch t := fn.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.Ident:
		return t.Name
	}
	return ""
}

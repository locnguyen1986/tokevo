package v1_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestNoTwoHandlersClaimTheSameV1Path(t *testing.T) {
	root := handlersRoot(t)
	type site struct{ file, pkg string }
	seen := map[string]site{}

	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, "route.go") {
			return err
		}
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return perr
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Register" || len(call.Args) < 2 {
				return true
			}
			method := methodOf(call.Args[0])
			lit, ok := call.Args[1].(*ast.BasicLit)
			if method == "" || !ok || lit.Kind != token.STRING {
				return true
			}
			p, uerr := strconv.Unquote(lit.Value)
			if uerr != nil {
				return true
			}
			if p == "" || p == "/" || strings.HasPrefix(strings.TrimPrefix(p, "/"), ":") {
				return true
			}
			rel, _ := filepath.Rel(root, path)
			pkg := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
			key := method + " " + p
			if prev, dup := seen[key]; dup && prev.pkg != pkg {
				t.Errorf("two handlers register %q: %s and %s.\n"+
					"gin panics on the second registration, so core does not start — it "+
					"does not silently prefer one. Give one of them a different path, or "+
					"remove the registration and keep the handler.", key, prev.file, rel)
				return true
			}
			seen[key] = site{file: rel, pkg: pkg}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk handler routes: %v", err)
	}
	if len(seen) == 0 {
		t.Fatal("found no Register calls; the walk is broken, not the code — a green " +
			"result here would mean nothing")
	}
	t.Logf("checked %d route registrations", len(seen))
}

func methodOf(arg ast.Expr) string {
	sel, ok := arg.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "http" {
		return ""
	}
	return strings.TrimPrefix(sel.Sel.Name, "Method")
}

func handlersRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("cwd: %v", err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", "..", "..", "..", "handlers"))
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("handlers root %s: %v", root, err)
	}
	return root
}

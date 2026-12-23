// Command routemanifest finds routes that core and the gateway register on gin
// directly instead of through contract.Registrar, which is what gives a route
// its RoutePolicy.
//
// Usage:
//
//	go run ./routemanifest [-root <dir>] [-check]
//
//	-root   path to services/ (default: ".")
//	-check  exit non-zero on findings
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// forbiddenMethods lists the gin.IRoutes / gin.IRouter methods that
// register routes, fallbacks, or static handlers directly.
var forbiddenMethods = map[string]struct{}{
	"GET": {}, "POST": {}, "PUT": {}, "PATCH": {}, "DELETE": {},
	"HEAD": {}, "OPTIONS": {}, "Any": {}, "Match": {}, "Handle": {},
	"NoRoute": {}, "NoMethod": {},
	"Static": {}, "StaticFS": {}, "StaticFile": {}, "StaticFileFS": {},
}

// scannedDirs are the services whose routes need a RoutePolicy. Auth and
// billing do not use the registrar.
var scannedDirs = []string{"core/internal", "gateway/internal"}

// allowedRoutes are the gateway's own direct registrations: two documents it
// answers itself, for anyone, and the fallback that applies its route table to
// everything it forwards.
var allowedRoutes = map[string]bool{
	"gateway/internal/server/server.go GET /healthcheck":                        true,
	"gateway/internal/server/server.go GET /.well-known/tokevo-authz-jwks.json": true,
	"gateway/internal/server/server.go NoRoute ":                                true,
}

type finding struct {
	File   string
	Line   int
	Method string
	Route  string // the path, when it is a literal
	Snip   string
}

func main() {
	root := flag.String("root", ".", "services/ root")
	check := flag.Bool("check", false, "exit non-zero on findings")
	flag.Parse()

	findings, err := scan(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Printf("routemanifest: %d direct gin registration(s) in %s\n", len(findings), strings.Join(scannedDirs, " and "))
	for _, f := range findings {
		fmt.Printf("  %s:%d  %s  %s\n", f.File, f.Line, f.Snip, f.Route)
	}
	if *check && len(findings) > 0 {
		os.Exit(1)
	}
}

// scan returns every direct registration that is not in allowedRoutes, ordered
// by file and line.
func scan(root string) ([]finding, error) {
	var findings []finding
	for _, dir := range scannedDirs {
		found, err := scanDir(root, dir)
		if err != nil {
			return nil, err
		}
		findings = append(findings, found...)
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		return findings[i].Line < findings[j].Line
	})
	return findings, nil
}

func scanDir(root, dir string) ([]finding, error) {
	var findings []finding
	fset := token.NewFileSet()

	walkRoot := filepath.Join(root, filepath.FromSlash(dir))
	err := filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "vendor" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)

		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			method := sel.Sel.Name
			if _, hit := forbiddenMethods[method]; !hit {
				return true
			}
			route := literalRoute(call)
			if allowedRoutes[rel+" "+method+" "+route] {
				return true
			}
			pos := fset.Position(call.Pos())
			findings = append(findings, finding{
				File:   rel,
				Line:   pos.Line,
				Method: method,
				Route:  route,
				Snip:   shortReceiver(sel),
			})
			return true
		})
		return nil
	})
	return findings, err
}

func literalRoute(call *ast.CallExpr) string {
	if len(call.Args) == 0 {
		return ""
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	route, _ := strconv.Unquote(lit.Value)
	return route
}

func shortReceiver(sel *ast.SelectorExpr) string {
	switch v := sel.X.(type) {
	case *ast.Ident:
		return v.Name + "." + sel.Sel.Name
	case *ast.SelectorExpr:
		return shortReceiver(v) + "." + sel.Sel.Name
	case *ast.CallExpr:
		return "<call>." + sel.Sel.Name
	}
	return "<expr>." + sel.Sel.Name
}

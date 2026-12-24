package usagetracking_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const coreInternalRoot = "../../../.."

type excusedSite struct {
	Count  int
	Reason string
}

var excusedSites = map[string]excusedSite{

	"internal/infra/billing/limit_reserver.go": {
		Count: 1,
		Reason: "Prospective usage-budget estimate for billing-disabled or unpriced admission. " +
			"EstimateCost does not persist an event; the actual execution ID still belongs to admission and settlement.",
	},
}

const usageTrackingImportPath = "tokevo/core/internal/domain/usage/usagetracking"

type literalSite struct {
	Path        string
	Line        int
	SetsFieldID bool
}

func (s literalSite) String() string {
	return fmt.Sprintf("%s:%d", s.Path, s.Line)
}

func TestEveryUsageEventSiteSetsAnExecutionID(t *testing.T) {
	sites := discoverUsageEventSites(t, coreInternalRoot)

	if len(sites) == 0 {
		t.Fatal("discovery found no usagetracking.UsageEvent literals; the walk is broken, " +
			"not the code — a green result here would be meaningless")
	}

	var missing []string
	excusedSeen := map[string]int{}
	for _, s := range sites {
		if entry, excused := excusedSites[s.Path]; excused {
			if s.SetsFieldID {
				t.Errorf("%s sets ExecutionID but its file is on the excused list (%s). "+
					"Either drop the allowlist entry or drop the field.", s, entry.Reason)
				continue
			}
			excusedSeen[s.Path]++
			continue
		}
		if !s.SetsFieldID {
			missing = append(missing, s.String())
		}
	}

	if len(missing) > 0 {
		t.Errorf("usagetracking.UsageEvent constructed without ExecutionID at:\n  %s\n\n"+
			"Every funnel site that persists a billable row must mint one with "+
			"usagetracking.NewExecutionID() (A0 EX-1/EX-2). If this site genuinely "+
			"records usage for work Tokevo did not perform, add it to excusedSites "+
			"with the reason.", strings.Join(missing, "\n  "))
	}

	for path, entry := range excusedSites {
		got := excusedSeen[path]
		if got == 0 {
			t.Errorf("excusedSites lists %q but discovery found no unminted UsageEvent literal "+
				"there; remove the stale entry", path)
			continue
		}
		if got != entry.Count {
			t.Errorf("excusedSites excuses %d unminted literal(s) in %q but discovery found %d. "+
				"A new UsageEvent appeared in an excused file — check whether it is billable "+
				"before raising the count.", entry.Count, path, got)
		}
	}
}

func TestFunnelConformanceIsRedOnAnUnsetSite(t *testing.T) {
	const unminted = `package fake

import "tokevo/core/internal/domain/usage/usagetracking"

func record() usagetracking.UsageEvent {
	return usagetracking.UsageEvent{UserID: 1, Model: "m", RecordTokenUsage: true}
}
`
	const minted = `package fake

import "tokevo/core/internal/domain/usage/usagetracking"

func record() usagetracking.UsageEvent {
	return usagetracking.UsageEvent{
		UserID:           1,
		ExecutionID:      usagetracking.NewExecutionID(),
		Model:            "m",
		RecordTokenUsage: true,
	}
}
`

	const aliasedUnminted = `package fake

import ut "tokevo/core/internal/domain/usage/usagetracking"

func record() ut.UsageEvent {
	return ut.UsageEvent{UserID: 1, Model: "m", RecordTokenUsage: true}
}
`

	for _, tc := range []struct {
		name    string
		src     string
		wantSet bool
	}{
		{"an unminted site is discovered and reported as missing", unminted, false},
		{"a minted site is discovered and accepted", minted, true},
		{"an unminted site behind an import alias is still discovered", aliasedUnminted, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			pkgDir := filepath.Join(dir, "fakeroute")
			if err := os.MkdirAll(pkgDir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.WriteFile(filepath.Join(pkgDir, "handler.go"), []byte(tc.src), 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}

			sites := discoverUsageEventSites(t, dir)
			if len(sites) != 1 {
				t.Fatalf("expected exactly 1 discovered site, got %d: %v", len(sites), sites)
			}
			if sites[0].SetsFieldID != tc.wantSet {
				t.Fatalf("expected SetsFieldID=%v, got %v for site %s", tc.wantSet, sites[0].SetsFieldID, sites[0])
			}
		})
	}
}

func usageTrackingLocalName(file *ast.File) (string, bool) {
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != usageTrackingImportPath {
			continue
		}
		if imp.Name == nil {
			return "usagetracking", true
		}
		switch imp.Name.Name {
		case ".":
			panic("funnel conformance: " + usageTrackingImportPath +
				" is dot-imported, which makes UsageEvent literals unfindable by selector; " +
				"the walk would silently stop covering that file")
		case "_":
			return "", false
		default:
			return imp.Name.Name, true
		}
	}
	return "", false
}

func discoverUsageEventSites(t *testing.T, root string) []literalSite {
	t.Helper()

	absRoot, err := filepath.Abs(root)
	if err != nil {
		t.Fatalf("abs %s: %v", root, err)
	}

	var out []literalSite
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}

		fset := token.NewFileSet()
		file, parseErr := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if parseErr != nil {
			return fmt.Errorf("parse %s: %w", path, parseErr)
		}

		rel, relErr := filepath.Rel(absRoot, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)

		local, imports := usageTrackingLocalName(file)
		if !imports {
			return nil
		}

		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			sel, ok := lit.Type.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != local || sel.Sel.Name != "UsageEvent" {
				return true
			}

			site := literalSite{Path: rel, Line: fset.Position(lit.Pos()).Line}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "ExecutionID" {
					site.SetsFieldID = true
				}
			}
			out = append(out, site)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", absRoot, err)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out
}

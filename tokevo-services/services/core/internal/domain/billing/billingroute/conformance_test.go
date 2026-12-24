package billingroute_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"tokevo/core/internal/domain/billing/billingroute"
)

const handlersRoot = "../../../handlers"

type registerSite struct {
	File   string
	Line   int
	Method string
	Path   string
}

func (s registerSite) String() string {
	return fmt.Sprintf("%s:%d  %s %q", s.File, s.Line, s.Method, s.Path)
}

type discovered struct {
	Package         string
	ReachesProvider bool
	MutatingRoutes  []registerSite

	Unresolvable []registerSite
}

var mutatingMethods = map[string]string{
	"MethodPost":  "POST",
	"MethodPut":   "PUT",
	"MethodPatch": "PATCH",
}

func discoverPackages(t *testing.T, root string) map[string]discovered {
	t.Helper()

	var dirs []string
	if err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err == nil && e.IsDir() && path != root {
			dirs = append(dirs, path)
		}
		return err
	}); err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}

	out := map[string]discovered{}
	for _, dir := range dirs {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		pkg := "handlers/" + filepath.ToSlash(rel)
		d := discovered{Package: pkg}

		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			path := filepath.Join(dir, name)
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}

			for _, imp := range file.Imports {
				v, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				if slices.Contains(billingroute.ProviderReachingImports, v) {
					d.ReachesProvider = true
				}
			}

			httpAlias := httpLocalName(file)

			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				var (
					method string
					rel    string
				)
				pos := fset.Position(call.Pos())
				switch sel.Sel.Name {
				case "Register":
					if len(call.Args) < 2 {
						return true
					}
					verb, class := classifyMethod(call.Args[0], httpAlias)
					switch class {
					case methodNonProducing:
						return true
					case methodUnknown:
						d.Unresolvable = append(d.Unresolvable, registerSite{
							File: path, Line: pos.Line, Method: "?", Path: "?",
						})
						return true
					default:
					}
					method = verb
					var pathOK bool
					if rel, pathOK = stringArg(call.Args[1]); !pathOK {
						d.Unresolvable = append(d.Unresolvable, registerSite{
							File: path, Line: pos.Line, Method: verb, Path: "?",
						})
						return true
					}
				case "RegisterCatchAll":
					if len(call.Args) < 1 {
						return true
					}
					var ok bool
					if rel, ok = stringArg(call.Args[0]); !ok {
						d.Unresolvable = append(d.Unresolvable, registerSite{
							File: path, Line: pos.Line, Method: catchAllMethod, Path: "?",
						})
						return true
					}
					method = catchAllMethod
				default:
					return true
				}

				d.MutatingRoutes = append(d.MutatingRoutes, registerSite{
					File: path, Line: pos.Line, Method: method, Path: rel,
				})
				return true
			})
		}
		out[pkg] = d
	}
	return out
}

const catchAllMethod = "ANY"

func stringArg(arg ast.Expr) (string, bool) {
	lit, ok := arg.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	v, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return v, true
}

var nonProducingMethods = map[string]bool{
	"MethodGet":     true,
	"MethodHead":    true,
	"MethodDelete":  true,
	"MethodOptions": true,
	"MethodTrace":   true,
}

type methodClass int

const (
	methodNonProducing methodClass = iota
	methodMutating
	methodUnknown
)

func classifyMethod(arg ast.Expr, httpAlias string) (string, methodClass) {
	sel, ok := arg.(*ast.SelectorExpr)
	if !ok {
		return "", methodUnknown
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok || httpAlias == "" || ident.Name != httpAlias {
		return "", methodUnknown
	}
	if verb, mutating := mutatingMethods[sel.Sel.Name]; mutating {
		return verb, methodMutating
	}
	if nonProducingMethods[sel.Sel.Name] {
		return "", methodNonProducing
	}
	return "", methodUnknown
}

func httpLocalName(file *ast.File) string {
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "net/http" {
			continue
		}
		if imp.Name == nil {
			return "http"
		}
		if imp.Name.Name == "." || imp.Name.Name == "_" {
			return ""
		}
		return imp.Name.Name
	}
	return ""
}

func conformance(found map[string]discovered) []error {
	var problems []error
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf(format, args...))
	}

	pkgs := make([]string, 0, len(found))
	for p := range found {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)

	for _, pkg := range pkgs {
		d := found[pkg]
		decl, declared := billingroute.DeclarationFor(pkg)

		if len(d.Unresolvable) > 0 && d.ReachesProvider {
			add("%s has %d registrar call(s) whose method or path could not be resolved "+
				"statically, so discovery cannot see what they mount:\n    %s\n"+
				"    Use a string literal and an http.Method* selector at the Register call, "+
				"or extend the walk. A route the gate cannot see is a route nobody classified.",
				pkg, len(d.Unresolvable), formatSites(d.Unresolvable))
		}

		if d.ReachesProvider && !declared {
			add("%s imports %s but has no entry in billingroute.Declarations().\n"+
				"    A handler package that can reach an upstream provider must state whether "+
				"its routes cost money (ADR-0002 AT-41). Add a PackageDeclaration; if none of "+
				"its routes produces a customer generation, say so with a Rationale and a "+
				"FollowUp for the cost the platform absorbs.\n"+
				"    Mutating routes found: %s",
				pkg, billingroute.ProviderReachingImport, formatSites(d.MutatingRoutes))
			continue
		}
		if !declared {
			continue
		}

		if decl.ReachesProvider != d.ReachesProvider {
			add("%s: declaration says ReachesProvider=%v but the source %s import %s",
				pkg, decl.ReachesProvider,
				map[bool]string{true: "does", false: "does not"}[d.ReachesProvider],
				billingroute.ProviderReachingImport)
		}

		if decl.MutatingRoutesAreProducers {
			declaredRoutes := 0
			for _, c := range decl.Producers {
				if c.Kind == billingroute.KindHTTPRoute && isMutating(c.Method) {
					declaredRoutes++
				}
			}
			if declaredRoutes != len(d.MutatingRoutes) {
				add("%s registers %d mutating route(s) but declares %d.\n"+
					"    Every POST/PUT/PATCH in a producing package must be classified, "+
					"because any of them can be the one that starts a generation.\n"+
					"    Registered: %s",
					pkg, len(d.MutatingRoutes), declaredRoutes, formatSites(d.MutatingRoutes))
			}
		}
	}

	problems = append(problems, billingroute.Validate()...)
	return problems
}

func isMutating(method string) bool {
	if method == catchAllMethod {
		return true
	}
	for _, v := range mutatingMethods {
		if v == method {
			return true
		}
	}
	return false
}

func formatSites(sites []registerSite) string {
	if len(sites) == 0 {
		return "(none)"
	}
	parts := make([]string, 0, len(sites))
	for _, s := range sites {
		parts = append(parts, s.String())
	}
	return "\n      " + strings.Join(parts, "\n      ")
}

func TestConformance_EveryProviderReachingRouteIsClassified(t *testing.T) {
	found := discoverPackages(t, handlersRoot)

	var reaching int
	for _, d := range found {
		if d.ReachesProvider {
			reaching++
		}
	}
	if reaching == 0 {
		t.Fatalf("discovery found no provider-reaching handler package under %s; "+
			"the import path %q has probably moved, and this check is passing vacuously",
			handlersRoot, billingroute.ProviderReachingImport)
	}

	if problems := conformance(found); len(problems) > 0 {
		for _, p := range problems {
			t.Errorf("%v", p)
		}
	}
}

func TestDiscovery_ParsesBothRegistrarArgumentShapes(t *testing.T) {
	const src = `package fake

import (
	"net/http"

	"tokevo/contract"
)

const proxyPath = "/constant/*path"

func mount(reg *contract.Registrar, policy contract.RoutePolicy, h func()) {
	reg.Register(http.MethodPost, "/generate", policy, nil)
	reg.RegisterCatchAll("/proxy/*path", policy, nil)
	reg.Register(http.MethodGet, "/list", policy, nil)
	reg.Register(http.MethodHead, "/probe", policy, nil)
	// DELETE changes state but cannot commission a generation, and the repo
	// registers dozens; flagging them would make the gate unusable.
	reg.Register(http.MethodDelete, "/gone", policy, nil)
	// None of these can be folded to a classified verb+path by the walk; all
	// must be REPORTED rather than silently skipped.
	reg.RegisterCatchAll(proxyPath, policy, nil)
	reg.Register(someVerb, "/varverb", policy, nil)
	// A real http.Method* constant that nobody has classified. Previously
	// treated as a read purely because its name starts with "Method".
	reg.Register(http.MethodConnect, "/tunnel", policy, nil)
}

var someVerb = http.MethodPost
`
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "fakeinfer")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "routes.go"), []byte(src), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	found := discoverPackages(t, dir)
	d, ok := found["handlers/fakeinfer"]
	if !ok {
		t.Fatalf("discovery missed the synthetic package; got keys %v", keysOf(found))
	}

	if len(d.MutatingRoutes) != 2 {
		t.Fatalf("expected 2 mutating mounts (POST + catch-all), got %d: %s",
			len(d.MutatingRoutes), formatSites(d.MutatingRoutes))
	}

	var sawPost, sawCatchAll bool
	for _, s := range d.MutatingRoutes {
		switch s.Method {
		case "POST":
			sawPost = true
			if s.Path != "/generate" {
				t.Errorf("POST path = %q, want /generate", s.Path)
			}
		case catchAllMethod:
			sawCatchAll = true
			if s.Path != "/proxy/*path" {
				t.Errorf("catch-all path = %q, want /proxy/*path", s.Path)
			}
		default:
			t.Errorf("unexpected discovered method %q", s.Method)
		}
	}
	if !sawPost {
		t.Error("the Register(http.MethodPost, path, …) shape was not discovered")
	}
	if !sawCatchAll {
		t.Error("the RegisterCatchAll(path, …) shape was not discovered — " +
			"its path argument is in position 0, not position 1")
	}

	if !isMutating(catchAllMethod) {
		t.Error("isMutating rejects the catch-all verb, so a declared catch-all can never balance")
	}

	if len(d.Unresolvable) != 3 {
		t.Errorf("expected 3 unresolvable mounts (constant path, variable verb, "+
			"unclassified http.MethodConnect), got %d: %s",
			len(d.Unresolvable), formatSites(d.Unresolvable))
	}

	for _, s := range d.Unresolvable {
		if s.Path == "/list" || s.Path == "/probe" || s.Path == "/gone" {
			t.Errorf("a non-producing verb was misreported as unresolvable at %s", s)
		}
	}
}

func TestClassifyMethodResolvesTheHTTPImport(t *testing.T) {
	parse := func(t *testing.T, src string) *ast.File {
		t.Helper()
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return f
	}

	t.Run("an aliased net/http import is still understood", func(t *testing.T) {
		f := parse(t, "package p\nimport nethttp \"net/http\"\nvar v = nethttp.MethodPost\n")
		if got := httpLocalName(f); got != "nethttp" {
			t.Fatalf("httpLocalName = %q, want nethttp", got)
		}
	})

	t.Run("a local identifier named http is not the package", func(t *testing.T) {
		f := parse(t, "package p\nvar v = 1\n")
		if got := httpLocalName(f); got != "" {
			t.Fatalf("httpLocalName = %q, want empty for a file that does not import net/http", got)
		}
		expr := parse(t, "package p\nvar v = http.MethodPost\n").Decls[0].(*ast.GenDecl).
			Specs[0].(*ast.ValueSpec).Values[0]
		if _, class := classifyMethod(expr, httpLocalName(f)); class != methodUnknown {
			t.Fatalf("expected methodUnknown when net/http is not imported, got class %v", class)
		}
	})
}

func keysOf(m map[string]discovered) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestConformance_IsRedOnAnUnclassifiedRoute(t *testing.T) {
	found := map[string]discovered{
		"handlers/embeddings": {
			Package:         "handlers/embeddings",
			ReachesProvider: true,
			MutatingRoutes: []registerSite{
				{File: "handlers/embeddings/route.go", Line: 42, Method: "POST", Path: "/embeddings"},
			},
		},
	}

	problems := conformance(found)
	if len(problems) == 0 {
		t.Fatal("conformance() accepted an unclassified provider-reaching package; " +
			"the AT-41 gate is not enforcing anything")
	}
	var named bool
	for _, p := range problems {
		if strings.Contains(p.Error(), "handlers/embeddings") {
			named = true
		}
	}
	if !named {
		t.Fatalf("conformance() failed but did not name the unclassified package; a gate "+
			"whose message does not point at the problem will be worked around. Got: %v", problems)
	}
}

func TestConformance_IsRedOnANewRouteInADeclaredPackage(t *testing.T) {
	decl, ok := billingroute.DeclarationFor("handlers/inference/chat")
	if !ok {
		t.Fatal("handlers/inference/chat must be declared for this test to mean anything")
	}
	if !decl.MutatingRoutesAreProducers {
		t.Fatal("handlers/inference/chat must assert MutatingRoutesAreProducers, or a new POST in it " +
			"would not be caught")
	}

	found := map[string]discovered{
		"handlers/inference/chat": {
			Package:         "handlers/inference/chat",
			ReachesProvider: true,
			MutatingRoutes: []registerSite{
				{File: "handlers/inference/chat/completion_route.go", Line: 50, Method: "POST", Path: "/completions"},
				{File: "handlers/inference/chat/completion_route.go", Line: 60, Method: "POST", Path: "/completions/batch"},
			},
		},
	}

	problems := conformance(found)
	var named bool
	for _, p := range problems {
		if strings.Contains(p.Error(), "registers 2 mutating route(s) but declares 1") {
			named = true
		}
	}
	if !named {
		t.Fatalf("adding a POST to a declared producing package must fail the gate. Got: %v", problems)
	}
}

func TestRegistry_IsInternallyConsistent(t *testing.T) {
	for _, p := range billingroute.Validate() {
		t.Errorf("%v", p)
	}
}

func TestRegistry_MustLookupPanicsOnAnUnknownRoute(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("MustLookup must panic on an unclassified route")
		}
		if !strings.Contains(fmt.Sprint(r), "AT-41") {
			t.Fatalf("the panic must say why, citing the rule; got %v", r)
		}
	}()
	_ = billingroute.MustLookup("POST", "/v1/nothing/here")
}

func TestRegistry_KnownRoutesResolve(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		producer     billingroute.Producer
		billable     bool
	}{
		{"POST", "/v1/chat/completions", billingroute.ProducerChatCompletions, true},
		{"POST", "/v1/messages", billingroute.ProducerMessages, true},
		{"POST", "/v1/messages/count_tokens", billingroute.ProducerMessagesCount, false},
		{"POST", "/v1/responses", billingroute.ProducerResponses, true},
		{"POST", "/v1/systemone", billingroute.ProducerSystemOne, true},
		{"POST", "/v1/images/generations", billingroute.ProducerImageGeneration, true},
		{"POST", "/v1/metrics/:taskId/v1/logs", billingroute.ProducerOTLPTaskLogs, false},
	} {
		c := billingroute.MustLookup(tc.method, tc.path)
		if c.Producer != tc.producer {
			t.Errorf("%s %s: producer = %q, want %q", tc.method, tc.path, c.Producer, tc.producer)
		}
		if c.Billable() != tc.billable {
			t.Errorf("%s %s: billable = %v, want %v", tc.method, tc.path, c.Billable(), tc.billable)
		}
		if c.RequiresAttempt() != tc.billable {
			t.Errorf("%s %s: RequiresAttempt = %v, want %v (a billable producer needs an "+
				"attempt row, and a non-billable one must not create money state)",
				tc.method, tc.path, c.RequiresAttempt(), tc.billable)
		}
	}
}

func TestRegistry_OTLPIsUsageOnly(t *testing.T) {
	c := billingroute.MustLookup("POST", "/v1/metrics/:taskId/v1/logs")
	if c.Charging != billingroute.ChargeNoneV1 {
		t.Errorf("OTLP must charge nothing in v1, got %q", c.Charging)
	}
	if c.Admission != billingroute.AdmissionNone {
		t.Errorf("OTLP needs no admission (AT-22: it produces no attempt at all), got %q", c.Admission)
	}
	if c.UsageKey != billingroute.UsageKeyOTLPRequestID {
		t.Errorf("OTLP keys usage on the exporter's namespace (A0 EX-4), got %q", c.UsageKey)
	}
	if c.ReachesProvider {
		t.Error("OTLP ingest records usage that already happened; it reaches no provider")
	}
}

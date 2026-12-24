// Command depguard enforces the gateway/core import fences and the billing provider fences from
// ee/docs/adr/0006-multi-provider-billing.md.
//
// Rules (matching .golangci.yml's depguard config):
//
//   - core/internal/gateway/...  must NOT import core/internal/handlers/...
//   - core/internal/handlers/... must NOT import core/internal/gateway/...
//   - core/internal/handlers/... must NOT import core/internal/infra/auth/...
//
// Plus a domain-purity rule:
//
//   - core/internal/domain/...   must NOT import core/internal/handlers/...,
//     core/internal/gateway/..., core/internal/bootstrap/...,
//     or core/internal/infra/...
//
// The packages of core's domain, handlers and repositories each sit in one of the
// areas listed in coreAreas; a package anywhere else is a violation.
//
// And three billing fences (MP-1 / MP-6 / R1):
//
//   - billing/...                must NOT import github.com/stripe/stripe-go,
//     except billing/internal/infrastructure/stripegw/
//   - billing/internal/app/...   must NOT import the stripegw or airwallexgw
//     adapter packages
//   - billing/internal/domain/... must NOT import billing's infrastructure,
//     app or http packages
//
// Communicate gateway → core (and the reverse) through tokevo/contract.
//
// Usage:
//
//	go run ./depguard         # report-only
//	go run ./depguard -check  # exit non-zero on findings
//
// Built to mirror routemanifest and forbiddenheaderlint so
// `make lint` keeps a single tool family.
package main

import (
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type rule struct {
	// File-prefix that the rule applies to, relative to services/.
	files string
	// Import-path prefixes that are forbidden inside that file tree.
	deny []string
	// Reason printed alongside any violation.
	reason string
	// allowFiles waives the rule for files whose relative path matches
	// any of the listed prefixes. Used for narrow exceptions like
	// "delegation imports are allowed in these two files only".
	allowFiles []string
}

var rules = []rule{
	{
		files:  "core/internal/gateway/",
		deny:   []string{"tokevo/core/internal/handlers/"},
		reason: "gateway must not import core handlers (communicate via tokevo/contract)",
	},
	{
		files:  "core/internal/handlers/",
		deny:   []string{"tokevo/core/internal/gateway/"},
		reason: "core handlers must not import gateway internals (communicate via tokevo/contract)",
	},
	{
		files:  "core/internal/handlers/",
		deny:   []string{"tokevo/core/internal/infra/auth/"},
		reason: "core never sees the user JWT; auth lives behind the gateway. Read contract.AuthorizedRequest instead.",
	},
	{
		files: "core/internal/domain/",
		deny: []string{
			"tokevo/core/internal/handlers/",
			"tokevo/core/internal/gateway/",
			"tokevo/core/internal/bootstrap/",
			"tokevo/core/internal/infra/",
		},
		reason: "domain stays neutral — no HTTP, no DB, no gateway/core dependencies",
	},
	{
		// AcceptGatewayJWT + the JWKS client are the only
		// places inside core/internal/handlers/ allowed to import the
		// delegation verifier. Every other core file must reach the
		// authenticated principal via contract.AuthorizedRequest.
		files:  "core/internal/handlers/",
		deny:   []string{"tokevo/contract/authz/delegation"},
		reason: "only core/internal/handlers/platform/middleware/accept_gateway_jwt.go and core/internal/handlers/platform/auth/ may import tokevo/contract/authz/delegation. Read contract.AuthorizedRequest instead.",
		allowFiles: []string{
			"core/internal/handlers/platform/middleware/accept_gateway_jwt.go",
			"core/internal/handlers/platform/middleware/accept_gateway_jwt_test.go",
			"core/internal/handlers/platform/auth/",
		},
	},
	{
		// Billing B3 / MP-1: exactly one Stripe
		// SDK major, imported ONLY by the Stripe adapter package. Tests included —
		// a test that signs a payload with the SDK is a test that stops proving
		// the fence holds. The Airwallex adapter has no SDK (net/http); its fence
		// is the package rule below.
		files:  "billing/",
		deny:   []string{"github.com/stripe/stripe-go"},
		reason: "B3 / MP-1: the Stripe SDK is imported only by ee/services/billing/internal/infrastructure/stripegw (the one adapter that owns it). Everything else goes through billing.PaymentProvider.",
		allowFiles: []string{
			"billing/internal/infrastructure/stripegw/",
		},
	},
	{
		// MP-1 / MP-6: the application and domain layers of billing import NO
		// adapter package. Classification is provider work, routing is domain
		// work; the seam between them is the port and the registry. Only the
		// HTTP boot wiring (server.go) may build an adapter.
		files: "billing/internal/app/",
		deny: []string{
			"tokevo/billing/internal/infrastructure/stripegw",
			"tokevo/billing/internal/infrastructure/airwallexgw",
		},
		reason: "MP-1 / MP-6: ee/services/billing/internal/app imports no payment adapter; every provider call resolves through billing.ProviderRegistry and every event is classified by billing.PaymentProvider.Classify.",
		// The ONE waiver: the DB-backed integration harness builds the real
		// Stripe adapter over the httptest fake, because what it proves is the
		// whole flow through the port. Production code in the package has no
		// waiver.
		allowFiles: []string{
			"billing/internal/app/deposits/harness_test.go",
		},
	},
	{
		// The same layering for auth: the domain is plain Go; each outer layer
		// depends only inward (http -> application -> repository/infrastructure
		// -> domain) and never on a layer above it.
		files: "auth/internal/domain/",
		deny: []string{
			"tokevo/auth/internal/application",
			"tokevo/auth/internal/http",
			"tokevo/auth/internal/infrastructure",
			"tokevo/auth/internal/repository",
		},
		reason: "layering: auth/internal/domain stays neutral - no use cases, no HTTP, no storage, no adapters",
	},
	{
		files:  "auth/internal/application/",
		deny:   []string{"tokevo/auth/internal/http"},
		reason: "layering: auth use cases know nothing about HTTP; http calls application, never the reverse",
	},
	{
		files:  "auth/internal/repository/",
		deny:   []string{"tokevo/auth/internal/application", "tokevo/auth/internal/http"},
		reason: "layering: auth storage implements what the use cases need; it must not call up into application or http",
		// Integration tests that drive a use case over the real store. Production
		// code in the package has no waiver.
		allowFiles: []string{
			"auth/internal/repository/postgres/mcp_clients_test.go",
			"auth/internal/repository/postgres/mcp_grants_test.go",
			"auth/internal/repository/postgres/mcp_review_regression_test.go",
			"auth/internal/repository/postgres/mcp_service_tokens_test.go",
			"auth/internal/repository/postgres/mcp_settings_test.go",
		},
	},
	{
		files: "auth/internal/infrastructure/",
		deny: []string{
			"tokevo/auth/internal/application",
			"tokevo/auth/internal/http",
			"tokevo/auth/internal/repository",
		},
		reason: "layering: auth adapters (identity directory, mailers) depend on the domain only",
	},
	{
		files:  "billing/internal/app/",
		deny:   []string{"tokevo/billing/internal/http"},
		reason: "layering: billing use cases know nothing about HTTP; http calls app, never the reverse",
	},
	{
		// contract is the seam between services. If it imported one, the seam
		// would become a coupling.
		files: "contract/",
		deny: []string{
			"tokevo/core/",
			"tokevo/auth/",
			"tokevo/billing/",
			"tokevo/gateway/",
		},
		reason: "tokevo/contract is shared by every service and imports none of them",
	},
	{
		// R1 for billing: the domain imports nothing from infrastructure, the
		// application layer or the HTTP layer.
		files: "billing/internal/domain/",
		deny: []string{
			"tokevo/billing/internal/infrastructure/",
			"tokevo/billing/internal/app/",
			"tokevo/billing/internal/http",
		},
		reason: "R1: ee/services/billing/internal/domain stays neutral — no adapter, no store, no HTTP. It declares the ports; infrastructure implements them.",
	},
}

// coreAreas are the parts core is divided into. See
// docs/architecture/overview.md for what belongs in each.
var coreAreas = []string{
	"billing", "catalog", "content", "inference", "insights",
	"limits", "people", "platform", "routing", "usage",
}

// coreLayers are the trees whose packages sit in an area.
var coreLayers = []string{
	"core/internal/domain/",
	"core/internal/handlers/",
	"core/internal/infra/database/repository/",
}

// misplaced says why the file at rel, whose package sits in one of coreLayers,
// is not at <layer>/<area>/<package>/, or "" when it is. A file directly in a
// layer belongs to the layer itself.
func misplaced(rel string) string {
	for _, layer := range coreLayers {
		rest, ok := strings.CutPrefix(rel, layer)
		if !ok {
			continue
		}
		parts := strings.Split(rest, "/")
		if len(parts) == 1 || len(parts) > 2 && slices.Contains(coreAreas, parts[0]) {
			return ""
		}
		return "core packages sit at " + layer + "<area>/<package>/, where the area is one of " + strings.Join(coreAreas, ", ")
	}
	return ""
}

type finding struct {
	File   string
	Line   int
	Import string
	Reason string
}

func main() {
	check := flag.Bool("check", false, "exit non-zero on findings")
	root := flag.String("root", ".", "services/ root (relative to cwd)")
	flag.Parse()

	rootAbs, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "depguard:", err)
		os.Exit(2)
	}
	findings := scan(rootAbs)

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Import < findings[j].Import
	})

	fmt.Printf("depguard: %d violation(s)\n", len(findings))
	for _, f := range findings {
		if f.Import == "" {
			fmt.Printf("  %s  %s\n", f.File, f.Reason)
			continue
		}
		fmt.Printf("  %s:%d  imports %s  — %s\n", f.File, f.Line, f.Import, f.Reason)
	}

	if *check && len(findings) > 0 {
		os.Exit(1)
	}
}

func scan(rootAbs string) []finding {
	var findings []finding

	_ = filepath.WalkDir(rootAbs, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		// Skip generated files & test fixtures
		if strings.HasSuffix(path, "_gen.go") {
			return nil
		}
		base := filepath.Base(path)
		if base == "wire_gen.go" {
			return nil
		}

		rel, err := filepath.Rel(rootAbs, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		// Skip vendor / swagger / cmd themselves
		if strings.HasPrefix(rel, "vendor/") || strings.HasPrefix(rel, "core/swagger/") {
			return nil
		}

		if reason := misplaced(rel); reason != "" {
			findings = append(findings, finding{File: rel, Line: 1, Reason: reason})
		}

		var matchedRules []rule
		for _, r := range rules {
			if !strings.HasPrefix(rel, r.files) {
				continue
			}
			// Skip rules that explicitly waive this file.
			waived := false
			for _, allow := range r.allowFiles {
				if strings.HasPrefix(rel, allow) {
					waived = true
					break
				}
			}
			if waived {
				continue
			}
			matchedRules = append(matchedRules, r)
		}
		if len(matchedRules) == 0 {
			return nil
		}

		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return nil
		}
		for _, imp := range f.Imports {
			pos := fset.Position(imp.Pos())
			val := strings.Trim(imp.Path.Value, `"`)
			for _, r := range matchedRules {
				for _, deny := range r.deny {
					// Match on path-segment boundaries: the import must BE the
					// denied package or live under it. Plain prefix matching
					// would also reject a sibling whose name merely starts with
					// the denied one (domain/foobar vs
					// domain/foo).
					denied := strings.TrimSuffix(deny, "/")
					if val == denied || strings.HasPrefix(val, denied+"/") {
						findings = append(findings, finding{
							File:   rel,
							Line:   pos.Line,
							Import: val,
							Reason: r.reason,
						})
					}
				}
			}
		}
		return nil
	})

	return findings
}

# tokevo-services/services/tools/depguard

## main.go

Command depguard enforces the gateway/core import fences and the billing provider fences from ee/docs/adr/0006-multi-provider-billing.md.

Rules (matching .golangci.yml's depguard config):

- core/internal/gateway/...  must NOT import core/internal/handlers/...
- core/internal/handlers/... must NOT import core/internal/gateway/...
- core/internal/handlers/... must NOT import core/internal/infra/auth/...

Plus a domain-purity rule:

- core/internal/domain/...   must NOT import core/internal/handlers/..., core/internal/gateway/..., core/internal/bootstrap/..., or core/internal/infra/...

The packages of core's domain, handlers and repositories each sit in one of the areas listed in coreAreas; a package anywhere else is a violation.

And three billing fences (MP-1 / MP-6 / R1):

- billing/...                must NOT import github.com/stripe/stripe-go, except billing/internal/infrastructure/stripegw/
- billing/internal/app/...   must NOT import the stripegw or airwallexgw adapter packages
- billing/internal/domain/... must NOT import billing's infrastructure, app or http packages

Communicate gateway → core (and the reverse) through tokevo/contract.

Usage:

```text
go run ./depguard         # report-only
go run ./depguard -check  # exit non-zero on findings
```

Built to mirror routemanifest and forbiddenheaderlint so `make lint` keeps a single tool family.

### `rule.files`

File-prefix that the rule applies to, relative to services/.

### `rule.deny`

Import-path prefixes that are forbidden inside that file tree.

### `rule.reason`

Reason printed alongside any violation.

### `rule.allowFiles`

allowFiles waives the rule for files whose relative path matches any of the listed prefixes. Used for narrow exceptions like "delegation imports are allowed in these two files only".

### `rules`

- `files:  "core/internal/handlers/",`: AcceptGatewayJWT + the JWKS client are the only places inside core/internal/handlers/ allowed to import the delegation verifier. Every other core file must reach the authenticated principal via contract.AuthorizedRequest.
- `files:  "billing/",`: Billing B3 / MP-1: exactly one Stripe SDK major, imported ONLY by the Stripe adapter package. Tests included — a test that signs a payload with the SDK is a test that stops proving the fence holds. The Airwallex adapter has no SDK (net/http); its fence is the package rule below.
- `files: "billing/internal/app/",`: MP-1 / MP-6: the application and domain layers of billing import NO adapter package. Classification is provider work, routing is domain work; the seam between them is the port and the registry. Only the HTTP boot wiring (server.go) may build an adapter.
- `allowFiles: []string{`: The ONE waiver: the DB-backed integration harness builds the real Stripe adapter over the httptest fake, because what it proves is the whole flow through the port. Production code in the package has no waiver.
- `files: "auth/internal/domain/",`: The same layering for auth: the domain is plain Go; each outer layer depends only inward (http -> application -> repository/infrastructure -> domain) and never on a layer above it.
- `allowFiles: []string{`: Integration tests that drive a use case over the real store. Production code in the package has no waiver.
- `files: "contract/",`: contract is the seam between services. If it imported one, the seam would become a coupling.
- `files: "billing/internal/domain/",`: R1 for billing: the domain imports nothing from infrastructure, the application layer or the HTTP layer.

### `coreAreas`

coreAreas are the parts core is divided into. See docs/architecture/overview.md for what belongs in each.

### `coreLayers`

coreLayers are the trees whose packages sit in an area.

### `misplaced`

misplaced says why the file at rel, whose package sits in one of coreLayers, is not at \<layer>/\<area>/\<package>/, or "" when it is. A file directly in a layer belongs to the layer itself.

### `scan`

- `if strings.HasSuffix(path, "_gen.go") {`: Skip generated files & test fixtures
- `if strings.HasPrefix(rel, "vendor/") || strings.HasPrefix(rel, "core/swagger/") {`: Skip vendor / swagger / cmd themselves
- `waived := false`: Skip rules that explicitly waive this file.
- `denied := strings.TrimSuffix(deny, "/")`: Match on path-segment boundaries: the import must BE the denied package or live under it. Plain prefix matching would also reject a sibling whose name merely starts with the denied one (domain/foobar vs domain/foo).

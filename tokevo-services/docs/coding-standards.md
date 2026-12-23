# Coding standards

How to write code here, and what the checks enforce. The rules of the [root agent guide](../../AGENTS.md) and the [backend agent guide](../AGENTS.md) (R1 to R12) come first and win on any conflict; money rules are in the [billing agent guide](../../ee/services/billing/AGENTS.md).

Within a file, match the existing style.

## Conventions for new Go code

These apply to code you write now; existing code is not rewritten to match.

| Area | Rule |
|---|---|
| Comments | None, except those a tool reads: directives, `//nolint` with its reason, `// orgscope:exempt`, and the annotations and field descriptions of the API document. Everything else goes in the [code notes](../../docs/code/README.md). |
| Interfaces | Declared by the package that uses them, limited to the methods it calls. Constructors return concrete types. No interface only to mock. |
| Wiring | Explicit constructor arguments, wired by hand in `cmd/<service>/main.go` for new services. No package-level mutable state, no `init()` side effects. |
| Context | `ctx context.Context` is the first parameter of anything that can block or do I/O. Never stored in a struct. |
| Errors | Wrap with `fmt.Errorf("...: %w", err)`; compare with `errors.Is` / `errors.As`. SQL, provider and stack details never reach a caller. No `panic` outside start-up. |
| Money | Never `float`. Exact amounts are decimal strings or the billing money types. |
| Time and randomness | Injected (a clock, an ID generator) so tests are deterministic. Store and compare times in UTC. |
| Logging | Never log tokens, API keys, passwords, secrets, card data or request bodies. |
| Config | Read once into a typed struct in `cmd`; fail fast when a value is missing or invalid. |
| Concurrency | Every goroutine has an owner and a stop path. Queues and caches are bounded. `go test -race` stays green. |
| Naming | Short package names that say what they hold; no `util`, `common`, `helpers` or `models` packages. |
| Tests | Table-driven unit tests for `domain` and the use cases; integration tests against real PostgreSQL for stores, not mocks. |

## Checks

Run these from `tokevo-services/` unless noted.

| Command | What it does |
|---|---|
| `make fmt` | Formats every module |
| `make lint` | `go vet`, the checks below, and API document drift |
| `make test` | Short unit tests in every module |
| `make golangci` | golangci-lint on new and changed code; `make golangci-all` reports everything |
| `make race` | `go test -race` on every module |
| `make verify` | `lint`, `golangci` and `race` |
| `make build` | Gateway, core, auth and billing |
| `make swagger`, `make swagger-all` | Regenerate the API documents for core, or for core and auth |
| `make -C services wire` | Regenerate dependency injection |
| `make test-e2e-all` | Every end-to-end suite, against a running stack |
| `pnpm --filter @tokevo/web exec tsc -b` *(root)* | Type check the customer app; `@tokevo/admin` for the console |
| `pnpm build` *(in `tokevo-docs`)* | Build the customer documentation; a missing navigation entry fails it |

What `make lint` enforces beyond `go vet`:

| Check | Rule |
|---|---|
| `routemanifest` | Every core and gateway route registers through `contract.Registrar`, except the gateway's own three listed in the check |
| `forbiddenheaderlint` | Handlers do not read raw identity headers |
| `depguard` | The import rules below |
| `billingclass` | Billing route classification |
| `scripts/ci/verify-*.sh` | No database in the gateway, no RBAC snapshot loading or identity-provider code in core, frozen API handlers, and grandfather files that only shrink |

`services/tools/depguard/main.go` is the only list of import rules:

- `contract` imports no service. In every service the domain imports no outer layer.
- In core, gateway and handler packages do not import each other. Handlers do not import `infra/auth` (read `contract.AuthorizedRequest`) or the delegation verifier, except `handlers/platform/middleware/accept_gateway_jwt.go` and `handlers/platform/auth/`.
- In auth and billing, use cases do not import `http`, and storage and adapters do not import use cases.
- In billing, only `stripegw` imports the Stripe SDK.

### golangci-lint

`make golangci` adds golangci-lint v2 (`.golangci.yml`): `errcheck`, `govet`,
`staticcheck`, `ineffassign`, `unused`, `errorlint`, `gosec`, `bodyclose`,
`noctx`, `rowserrcheck`, `sqlclosecheck`, `exhaustive` and `nolintlint`.

- **It gates new and changed lines**, not the existing backlog
  (`--new-from-rev`, against the merge base with `origin/main`). `make
  golangci-all` prints everything. Fix findings in files you touch; do not add a
  suppression to make a PR pass.
- Every `//nolint` names the linter and gives a reason (`nolintlint` enforces it):
  `//nolint:gosec // G115: value is bounded by the column type`.
- A linter is added or removed by a reviewed change that names the defect class it
  prevents.

## TypeScript and React

Use pnpm with the single root lockfile. Shared versions are in the `catalog:` block of `pnpm-workspace.yaml`; run `pnpm install` after editing it. A new workspace goes under `packages/` or in an app folder listed there.

### Design system (`@tokevo/ui`)

- All standard UI primitives live in `packages/ui/src/components/`, consumed via `import { X } from "@tokevo/ui"`
- Do **not** create per-app `components/ui/` directories
- Add framework-generic primitives to `@tokevo/ui`; keep app-specific compositions in the app
- Tokens live in `packages/ui/src/tokens/tokens.css`, consumed via `@import "@tokevo/ui/tokens.css"`
- Colors in TS/TSX must come from CSS variables (`var(--status-blocked)`, etc.), not hardcoded hex
- For opacity over a token: `color-mix(in srgb, var(--token) NN%, transparent)` — not hex-alpha suffixes
- Segmented controls / filter chips: use `<ToggleGroup variant="segmented">` from `@tokevo/ui`
- Co-locate stories with components: `button.tsx` next to `button.stories.tsx`
- `import * as React from "react"` is required at the top of every `.tsx` file (JSX desugars against it)
- Use `function X({ className, ...props })`, not `React.forwardRef`
- Add `data-slot="<name>"` to rendered elements for E2E selectors
- Use `cn()` from `../lib/utils` to merge classes

### Component pattern
```tsx
import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "../lib/utils";

const myThingVariants = cva("base classes", {
  variants: { variant: { default: "...", outline: "..." } },
});

interface MyThingProps extends VariantProps<typeof myThingVariants> {
  className?: string;
  // ...other props
}

export function MyThing({ className, variant = "default", ...props }: MyThingProps) {
  return (
    <div data-slot="my-thing" className={cn(myThingVariants({ variant }), className)} {...props}>
      ...
    </div>
  );
}
```

### Story pattern
```tsx
import * as React from "react";
import type { Meta } from "@storybook/react";
import { MyThing } from "./my-thing";

const meta: Meta<typeof MyThing> = { title: "Components/MyThing", tags: ["autodocs"] };
export default meta;
export function Default() { return <MyThing />; }
```

### Adding a primitive

1. Create `packages/ui/src/components/my-thing.tsx` with the pattern above.
2. Put `my-thing.stories.tsx` beside it.
3. Export it from `packages/ui/src/index.ts`.

## Docker

- Lite's image is `infra/docker/lite.Dockerfile`. The multi-container stack's Compose files and Dockerfiles are in `ee/infra/docker/`.
- Keep the `COPY packages/ui/src` line in the app Dockerfiles. `inject-workspace-packages=true` needs the workspace source on disk before `pnpm install`.

# tokevo-web/src

## index.css

- `@source '../../packages/ui/src/**/*.{ts,tsx}';`: Workspace path (not the node_modules symlink) — Tailwind v4's content scanner doesn't traverse pnpm symlinks reliably, so `has-[…]` and other arbitrary variants in @tokevo/ui sources weren't being detected.
- `@import "@tokevo/ui/tokens.css";`: Brand tokens (brand orange + warm surfaces, light + dark). Owned by packages/ui (@tokevo/ui); shared with the docs app. tokevo-web layers app-specific radius + shadow + font tokens below.
- `:root {`: App-specific tokens (override or extend the shared brand). Color and surface tokens come from @tokevo/ui/tokens.css above.
- `--radius: 0.625rem;`: Slightly larger base radius than platform — tokevo's industrial-feel design.
- `--shadow-card-base: 0 1px 2px rgba(0,0,0,0.08), 0 4px 12px rgba(0,0,0,0.10);`: Custom shadow tokens (tokevo-specific; not shared brand).
- `svg {`: Icons take their size from the component that renders them (Button,

  ```text
  PageHeader, StatCard… all set size-* on their svg). A global width/height
  here used to defeat every one of those rules, so icons were 14px
  everywhere regardless of context. Stroke weight stays a global.
  ```
- `::view-transition-old(root),`: View Transition API for theme toggle

## main.tsx

Import the generated route tree

Route components are code-split (autoCodeSplitting in vite.config.ts); a stale tab that asks for a chunk a newer deploy removed reloads once.

A signed-in cold load starts the workspace's first reads (organizations, RBAC snapshot, feature switches) now, in parallel with the route chunks, instead of after the page has rendered. See boot-prefetch.ts.

The first page's code is requested now, beside its access check. The router asks for a route's chunk only once that route's beforeLoad has resolved, so on a guarded page (People, Organization settings) the organization and RBAC reads and the chunk download ran one after the other. These are the chunks the navigation is about to request anyway; a failure here is left to it.

Register the router instance for type safety

### `router`

Create a new router instance. Paths no route claims — old /admin/platform and /admin/members bookmarks among them — render NotFoundPage instead of the router's bare "Not Found". RoutePending covers a route chunk that is slow to arrive (after the router's default pending delay).

- `defaultPreload: "intent",`: Hovering or focusing a link fetches that route's code (and runs its cached access check), so the click does not start with a chunk download.

### `onResolved`

Only a completed navigation may resume analytics suppressed by index.html. URL scrubbing alone leaves the document on the callback and must not resume it.

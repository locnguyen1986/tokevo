# tokevo-admin/src

## index.css

- `@source '../../packages/ui/src/**/*.{ts,tsx}';`: Workspace path (not the node_modules symlink) — Tailwind v4's content scanner doesn't traverse pnpm symlinks reliably, so `has-[…]` and other arbitrary variants in @tokevo/ui sources weren't being detected.
- `@import "@tokevo/ui/tokens.css";`: Brand tokens (brand orange + warm surfaces, light + dark). Owned by packages/ui (@tokevo/ui); shared with the docs app. tokevo-web layers app-specific radius + shadow + font tokens below.
- `--color-status-backlog: var(--status-backlog);`: Status / priority / identity — exposed as Tailwind theme colors so the PM views can use them via `bg-status-blocked`, `text-priority-urgent`, `bg-identity-3` etc. instead of hardcoded hex. Source vars live in @tokevo/ui/tokens.css and switch with light/dark mode.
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

Route components are code-split (autoCodeSplitting in vite.config.ts); a stale tab that asks for a chunk a newer deploy removed reloads once.

## vite-env.d.ts

reactflow ships its stylesheet without a type declaration.

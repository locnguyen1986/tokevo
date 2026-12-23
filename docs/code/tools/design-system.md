# tools/design-system

## check-palette-classes.mjs

Design-system guard: forbid Tailwind PALETTE utilities in app/package source. Colors must route through @tokevo/ui's semantic tokens (packages/ui/src/tokens/ _tokens.generated.css → bg-background, text-foreground, bg-destructive, text-warning, bg-success, text-muted-foreground, the --status-\* roles, …) instead of raw palette classes like bg-amber-500 or text-neutral-900, which drift off the theme and break dark mode.

Forbidden:

1. palette-scale classes:  text-amber-600, dark:bg-emerald-500/10, …
2. solid white/black roles: text-white, bg-black (NOT bg-black/50 — alpha scrims/materials are legitimate)

Escape hatch: append `palette-ok (reason)` in a comment on the same line — the reason is mandatory so the exception list stays auditable.

Scan only when executed directly — the probe suite imports checkLine without paying for (or failing on) a full tree walk. Compare realpaths: the ESM loader resolves symlinks in import.meta.url but argv[1] arrives as typed.

### `SCAN_ROOTS`

Tokevo's web apps + the shared design system. packages/ui is the source of truth for tokens and should itself be clean (it defines the roles, not consume raw palette). tokevo-docs (Fumadocs/MDX) is intentionally out of scope.

### `PREFIXES`

- `'text-shadow|text|bg|border(?:-[trblxyse])?|inset-ring|inset-shadow|ring|ring-offset|outline|fill|stroke|fr...`: border(-t/r/b/l/x/y/s/e) covers side-specific border colors; text-shadow, inset-ring, inset-shadow are Tailwind v4.1+ color utilities.

### `VARIANTS`

A variant chain, allowing the legacy leading-! important marker after it (hover:!bg-red-500) or standalone (!bg-red-500) — both still compile in v4.

### `PALETTE_SCALE`

1. any variant-prefixed palette-scale class, with or without /alpha

### `SOLID_WB`

2. solid white/black role classes; /alpha (materials: scrims, glass) is allowed

### `checkLine`

Classify one source line. Exported so the probe suite (check-palette-classes.test.mjs) pins the regex + marker semantics in CI. Returns null (clean), {kind: 'violation', match} for a forbidden class, or {kind: 'bare-marker'} for a palette-ok escape missing its "(reason)".

- `return /palette-ok\s*\([^)]*\S[^)]*\)/.test(line) ? null : { kind: 'bare-marker' };`: The escape is a reviewed exception list: a bare marker without a parenthesized reason is itself a violation.

### `main`

- `readdirSync(base);`: skip roots that don't exist in this checkout

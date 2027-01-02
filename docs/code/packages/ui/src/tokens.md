# packages/ui/src/tokens

## _tokens.generated.css

Brand token values for @tokevo/ui (light and dark). Keep in sync with tokens.css.

## tokens.css

@tokevo/ui — brand tokens.

Color / radius / status / priority / identity tokens live in _tokens.generated.css next to this file.

This file keeps only the web-only machinery that has no React Native equivalent.

- `:root {`: Accessible web action colors. The upstream token generator is not part of this repository; keep these overrides here rather than editing generated CSS. Light mode uses fig with white text; dark mode uses pale orchid with dark ink. The scheme is in docs/brand.md. Both button pairs retain contrast when hovered.
- `:root {`: Chart series 6–8. The generated file stops at --chart-5; a grouped usage series (tokens by model, top N) needs up to eight distinct identities before folding the tail into "other". These ride the palette vars, which the generated .dark block re-points, so they track dark mode like chart-1..5. Fold them into the generated tokens and delete this block when the generator carries them.

Utilities

Tailwind v4 @utility directive. Each entry below registers a class (e.g. `text-eyebrow`) that consumers apply via the `className` prop on any element or primitive.

- `@utility text-eyebrow {`: Small-caps section label / panel-header treatment. Use for above-headline eyebrow text: panel headers in dashboards, sidebar group labels, settings subsection headers, table-section dividers. Not appropriate for body copy or primary titles.
- `font-size: 0.6875rem;`: = 11px at default root font-size; scales with root
- `@utility interactive-brightness {`: Filter-based hover/active brightness — for surfaces where a bg-color overlay isn't appropriate (e.g. the default brand button, which sits on a solid primary bg that doesn't have a semantic lighter/darker variant). Reads from --state-hover-brightness and --state-active-brightness tokens so theme overrides flow through without touching component code.

# tokevo-docs/app

## global.css

- `#nd-docs-layout > [class*="grid-area:tabs"] {`: Hide built-in fumadocs LayoutTabs (replaced by custom TopTabs)
- `#nd-docs-layout {`: Offset sidebar and TOC for sticky TopTabs (must override inline style)
- `@media (max-width: 767px) {`: On mobile TopTabs is hidden, so reset the row offset
- `@media (max-width: 767px) {`: On mobile, let the TOC popover expand naturally instead of overlapping content
- `@media (min-width: 768px) {`: Hide sidebar header on desktop (logo/collapse moved to TopTabs) — keep visible on mobile for drawer
- `.guide-figure, .guide-screenshot, .guide-path { margin: 1.75rem 0; }`: Customer-guide figures use the docs theme and reflow instead of shrinking text.
- `.dark {`: The dark theme shares its colors with the tokevo.dev front page.

## layout.tsx

### `withAgentIcons`

- `return { ...tree, fallback: undefined, children: injectIcons(tree.children) };`: Fumadocs adds unlisted pages back as fallback tabs. Keep legacy URLs available through the source, but show only the configured navigation.

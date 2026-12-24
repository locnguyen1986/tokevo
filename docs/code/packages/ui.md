# packages/ui

## vitest.config.ts

Unit tests for the package's logic-bearing helpers (cn, useIsMobile, FieldError). Storybook + axe + Chromatic cover rendering/a11y/visual regression; this covers the pure logic those layers don't exercise.

## vitest.setup.ts

Unmount React trees between tests so DOM queries don't leak across cases.

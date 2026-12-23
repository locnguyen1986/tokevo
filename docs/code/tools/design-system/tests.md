# tools/design-system: tests

## check-palette-classes.test.mjs

Probe suite for the palette guard's line semantics (checkLine). Pins the documented catch/allow contract so regex edits regress loudly in CI — design-guard.yml runs `node --test tools/design-system/` (dependency-free, node:test only, matching the guard script itself).

Every probe wraps the class in a realistic JSX attribute, since the regex boundary classes key off the surrounding quote/space characters.

### `CATCH`

Forbidden: palette-scale classes (incl. side borders, variants, alpha, leading/trailing important, v4.1+ color utilities) + solid white/black roles.

### `ALLOW`

Allowed: semantic tokens, alpha white/black materials, non-color utilities that share a prefix with a color utility.

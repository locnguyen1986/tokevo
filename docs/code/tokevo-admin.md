# tokevo-admin

## eslint.config.js

ESLint configuration for the platform console (React + TypeScript)

### `typescriptConfig`

- `"@typescript-eslint/no-unused-vars": "off",`: Disabled in favor of `unused-imports/no-unused-vars` which understands the same `_`-prefix convention but coordinates with the import sweep.

### `unusedImportsConfig`

- `"unused-imports/no-unused-imports": "error",`: Auto-removes imports that no symbol references. Safe + auto-fixable by `eslint --fix`. Keeps imports tidy without manual policing.
- `"unused-imports/no-unused-vars": [`: Same intent as @typescript-eslint/no-unused-vars but cooperates with the import sweep. `_`-prefixed args are ignored (function-arg slots that exist for signature compatibility).

## vite.config.ts

The platform-administrator console. Deployed separately from the customer app, so its bundle contains only platform surfaces — no chat, no conversations, no end-user API-key management, and none of the organization-scoped admin area.

Route components load lazily. A route file must export only `Route` and import types with `import type`: any other export, or an import left holding only an inline `type` specifier once the component is split out, pins that code in the entry chunk.

Baked in at build time, exactly as the customer app does it.

## vitest.config.ts

Standalone Vitest config, mirroring tokevo-web's, and kept separate from vite.config.ts so the build pipeline is untouched. The default environment is `node`; a suite that renders components starts with `// @vitest-environment jsdom`.

Build-time globals injected by vite's `define` in vite.config.ts. Mirror the ones modules read at import time so importing them under Vitest does not throw ReferenceError.

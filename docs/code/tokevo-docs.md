# tokevo-docs

## next.config.mjs

### `workspaceRoot`

Workspace root (tokevo-docs -> ..). Needed so the `standalone` build traces pnpm workspace node_modules from the repo root; without it Next guesses the app dir and the Docker image ships a broken server.js.

### `config`

- `turbopack: {`: Both must point at the workspace root: Turbopack (dev) and the webpack `standalone` file-tracer (Docker) otherwise disagree on where workspace node_modules live, and Next errors when the two roots differ.

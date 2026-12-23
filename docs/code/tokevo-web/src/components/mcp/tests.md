# tokevo-web/src/components/mcp: tests

## mcp-authorize-view.test.tsx

Static markup only: the web app's Vitest runs in node, no DOM. The route (routes/mcp.authorize.tsx) feeds these states from its effects.

### `design tokens`

- `` const palette = /(?:^|[\s"'`:])!?(?:text|bg|border|ring|fill|stroke)-(?:(?:slate|gray|zinc|neutral|stone|re... ``: The palette guard (tools/design-system) forbids raw palette classes; every state of this page uses semantic tokens instead.

## organization-tokens-capability.test.tsx

### `mocks`

DOM-free dialog harness: run its real loader and captured form handlers, retaining only the dialog's useState values between static renders.

## organization-tokens.test.tsx

Static markup only: the web app's Vitest runs in node, no DOM.

### `mcpActorLabel`

- `expect(mcpActorLabel({ actor_id: "7", grant_id: "" }, null)).toBe("User 7");`: The caller's member id is not known yet: nobody is called "You".

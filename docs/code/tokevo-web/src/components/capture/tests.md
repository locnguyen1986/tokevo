# tokevo-web/src/components/capture: tests

## capture-conversation.test.tsx

The drawer's Conversation tab across the three request/response dialects. Rendered to static markup (the web app's Vitest runs in node, no DOM): what an admin reads has to come out of each shape the same way.

### `buildConversation`

- `expect(c.items[1].turn).toBe(1);`: The tool loop's user message is not a new turn.

## capture-download-links.test.tsx

A capture download link is offered three ways: a served route is a button that fetches with the token, an absolute presigned URL is a plain anchor, and anything else (a relative link that failed the served-route check) gets no link at all, since it would resolve against the web app.

## capture-import.browser.test.tsx

The whole way through the dialog in a DOM, and that the key is not left in the page.

## member-self-export.test.tsx

Members' own exports: the reasons "Export my data" is unavailable, and the administrator's list telling an organization export from a member's own.

# tokevo-web/src/components/mcp

## mcp-activity.tsx

### `Props`

tokenLabels names the organization's MCP tokens and its MCP principal.

## mcp-authorize-model.ts

The consent page's decisions, as plain functions so tests exercise the shipped rules (the web app's Vitest renders static markup, no effects).

### `defaultMcpOrganization`

defaultMcpOrganization picks the organization a connection binds to. A client that named one gets exactly that one (or none, when the member does not belong to it). Otherwise: the member's personal organization, then the browser's active one, then the first membership.

### `initialMcpConsent`

Summaries are opt-in: every requested scope except them starts checked.

### `toggleMcpConsent`

toggleMcpConsent keeps summaries tied to insights.

### `McpRedirectTarget.host`

host[:port] the browser returns to after the decision.

### `McpRedirectTarget.loopback`

An app on this computer (http loopback), not a website.

### `McpApproveInput.canAdminister`

org.admin at the chosen organization; null while permissions load.

### `mcpApproveBlocker`

mcpApproveBlocker says why Approve is unavailable, or null when it is not. Every blocked state has a sentence the page shows next to the button.

### `mcpDecisionError`

mcpDecisionError turns a refused decision into a sentence. Auth answers OAuth-style codes ("invalid_request") that mean nothing to a person.

## mcp-authorize-view.tsx

The standalone MCP consent page (/mcp/authorize), the MCP counterpart of `tokevo login`'s /cli/authorize: minimal chrome, one decision. The route (routes/mcp.authorize.tsx) owns loading and effects; this view renders one state, so every state is testable as static markup.

### `McpReview.client`

null while loading or when the lookup failed (the client id is shown).

### `McpAuthorizeState`

- `| { kind: "invalid"; message: string; deny?: { pending: boolean; error: string | null } }`: deny: the request itself is usable, so the member may still refuse it.

## mcp-connect.ts

### `mcpAddCommand`

The one-line Claude Code command that connects a standard MCP client.

## mcp-page.tsx

McpPage is the Organization settings → MCP tab: how to connect a client, a member's own connections, and for an administrator the organization's MCP tokens and its MCP activity. The consent screen is the standalone /mcp/authorize (routes/mcp.authorize.tsx). The page header and the tabs are the route's (routes/admin/organization/mcp.tsx).

### `McpConnectPanel`

McpConnectPanel leads with the one line a standard MCP client needs: it discovers OAuth, registers itself and opens the consent page. The local CLI bridge stays as the alternative for clients without OAuth.

## organization-tokens-model.ts

### `loadMcpApplications`

Enabled applications only. A failed load throws, so no token can be created meanwhile.

### `mcpApplicationSelectionError`

Fail closed until applications are known and the issuer chose a binding.

### `mcpTokenErrorMessage`

Readable message for an MCP token refusal.

### `McpTokenLabels`

Who an MCP access record was made by, for the activity table.

### `McpTokenLabels.principalUserId`

The organization's MCP principal: every token's calls made without a member.

### `McpTokenLabels.names`

Token names by token id (an access record's grant_id).

### `mcpActorLabel`

callerId is the caller's member id (the roster row marked is_self), not the signed-in subject.

## organization-tokens.tsx

### `OrganizationMcpTokens`

The organization's MCP service tokens, for its administrators. A token belongs to the organization, not to a person or an agent.

### `CreateMcpTokenDialog`

- `const apps = useLoaded(() => loadMcpApplications(organizationId), [organizationId], organizationId > 0);`: Only the explicit no-registry capability permits organization-only selection.

### `submit`

- `if (!isCurrent()) {`: A write must act in the organization the dialog was opened in.

### `McpSecret`

The one-time secret of a freshly minted MCP token. Never stored client-side.

# tokevo-services/services/core/internal/handlers/insights/insightsmcp: tests

## handler_test.go

### `TestMCPOAuthGrantWithoutEmail`

A standard MCP client (Claude Code, Cursor) holding a person's OAuth grant sends no X-Tokevo-User-Email and no user_email argument: the grant names the caller. A mismatched email in either place is still refused.

- `result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "tokevo_usage_summary", Arguments: map[string...`: A supplied blank email names nobody: refused, unlike an omitted one.

### `TestMCPTransportBoundaries`

- `if test.email != "" {`: "" sends no header; " " sends a present blank one.

### `serviceActor`

serviceActor is an organization's service token acting as the organization's MCP principal.

### `TestMCPServiceTokenActsForTheOrganization`

- `require.Contains(testContext, string(encoded), grantaccess.EmailHeader, tool.Name)`: Offered for a caller that names a member; refused below without one.

### `TestMCPServiceTokenActsForAMember`

A service token acting for the member its caller names reads as that member: "self" is theirs, and the organization only as far as their own role reaches.

- `for _, arguments := range []map[string]any{{"scope": "organization"}, {"scope": "member", "member_email": "...`: Neither the organization, another member, nor another caller email: the member's own role grants none, whatever the token could read.
- `for _, email := range []string{"", "member@example.test"} {`: The header must name the member the grant was resolved for.

### `TestMCPServiceTokenActsForAnAdmin`

A member whose own role reads the organization keeps that reach through the token, up to the token's scopes.

### `TestMCPServiceTokenActsForAnAlias`

Through an identity-domain alias the header may name the member by the address the caller knows; the envelope says which.

### `TestMCPAgentServiceTokenStillReadsTheOrganization`

A token issued to an agent under the earlier agent-owned scheme may still be in flight during a deploy: it reads exactly like an organization's token, labelled with its agent.

### `TestMCPServiceTokenActsByDelegation`

An application's token acting for a member by delegation reads as that member, names the account, the application and the consent, and accepts no email and no other account.

## tool_error_code_test.go

### `TestToolErrorCodeMapsSummaryStates`

The summary tool answers the same codes as the analytics route: pending while a summary may come, no_prompts when none will, never an outage.

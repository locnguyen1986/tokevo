# qa/insights: tests

## budgets-acceptance.spec.ts

### `failed organization lookup shows unavailable instead of an endless budget skeleton`

- `await expect(page.getByRole('alert')).toContainText('Your organizations could not be verified (503)');`: Sign-in verifies the memberships before the app opens. A failed lookup now stops on the account-setup recovery screen (with a retry) rather than on a Budgets page that has no organization: either way no skeleton spins and no budget is requested or shown.

## cli-approval.spec.ts

Force the inherited theme too, so the regression cannot pass just because this browser's theme-storage preference differs from the application.

## create-organization.spec.ts

### `fixture`

Synthetic responses only: these tests never create a deployed organization.

- `const requested = route.request().postDataJSON().organization_id as number;`: Sign-in persists the implicit selection of the existing organization before provisioning; that write is not a switch to the new organization.

## legacy-addresses.spec.ts

An old address must land on its new page before the login gate runs, so a signed-out visitor returns to the new page after signing in.

## mcp-connections.spec.ts

The page is Organization settings → MCP now; the old path forwards there.

### `fixture`

- `if (url.origin === 'http://localhost:61234' || url.origin === 'http://127.0.0.1:51234') return route.fulfil...`: The MCP client's own loopback callback: answered here so the test sees the browser arrive with the code.

### `consentLink`

An old CLI-printed consent link (organization pinned); it forwards to the standalone /mcp/authorize with the query intact.

### `standardClientLink`

What auth's authorize redirect sends a standard MCP client (Claude Code) to: a self-registered client, a loopback callback, no organization_id.

### `a standard MCP client can be denied and the member may pick another organization`

- `expect(state.approvals[0]).toMatchObject({ client_id: registeredClient, approve: false });`: A denial sends the request as the client made it: no organization.

### `consent starts without summaries and rejects an untrusted callback`

- `expect(page.url()).toContain('/mcp/authorize?');`: The consent link names the old path; it lands on /mcp/authorize with its query.

### `foreign organization connections and consent are refused`

- `` state.callback = `http://127.0.0.1:51234/callback?${new URLSearchParams({ error: 'access_denied', state: 's... ``: Deny still works: it sends the original request, pinned organization included, and returns to the client.

## organization-insights.spec.ts

Home v2 is second person for everyone: the greeting h1, the glance tiles and the caller's OWN metered usage (the me surface, pinned to the active organization). An owner additionally reads the organization's series for the wallet runway, never its summary.

The old Organization member directory (with its "View spending for" action) moved to People: the member's name is the link to their detail page, and the usage figures are shown only to a caller with organization usage access.

### `fixture`

- `return send({ error: 'Not part of this fixture' }, 503);`: Other analytics products are unavailable here, never malformed success.
- `return send({ data: [], items: [], assignments: [], permissions: {} });`: Unrelated directory/keys/legacy sidebar reads are empty in this fixture.

### `advanced`

Detail depth is a stored UI preference that defaults to Simple, which hides the Leaderboard, Efficiency, Budgets & policies and Value tabs. Specs that drive those tabs opt into Advanced the way a user's saved choice would.

### `outages are unknown and retryable; empty data is a distinct state`

- `const state = await fixture(page, 'member'); state.summaryError = true;`: A member sees the spend tile (an owner sees the wallet there instead).
- `await expect(page.getByTestId('home-spent')).toContainText('Unavailable');`: Home v2: a failed usage read is "Unavailable" on the spend tile, never a zero or a dash.

## reconciliation.spec.ts

### `Insights displays distinct reconciliation denominators`

- `if (url.pathname === '/v1/me/active-organization' && route.request().method() === 'PUT') return send({ acti...`: Sign-in persists the implicit organization selection; it is the only write besides the post-login bootstrap, answered as an excluded identity.

## setup.spec.ts

### `Person`

Synthetic responses only: no provider, key or invitation is created.

### `an administrator adds priced models and sees the first request arrive`

- `await expect(models.getByRole('button', { name: 'Use 2 models' })).toBeDisabled();`: A model without a price cannot be saved: its use would be counted as free.

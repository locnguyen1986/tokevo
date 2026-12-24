# qa/billing: tests

## billing-ux.spec.ts

### `auto top-up: no-card guidance, default-card return, explicit review and enable`

- `await page.goto("/settings/billing?setup=sample-setup");`: Provider-return route re-reads cards and resumes only this account's setup.

### `account changes during purchase review close the old dialog and discard its draft`

- `state.org = 43;`: Another tab changed the server's active organization.

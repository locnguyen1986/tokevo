# tokevo-web/src/routes/settings

## billing.tsx

### `SettingsBillingRoute`

The deployment decides first: on a deployment without the billing service (Tokevo Lite) nothing here may request `/v1/billing/*`, so the billing page mounts only once the server has said billing exists.

- `return (`: The deployment could not be asked whether it has billing: keep the billing page unmounted (no billing request) and offer a retry.

### `BillingNotAvailable`

Shown where the deployment has no billing: usage is still metered and priced.

### `SettingsBillingPage`

- `<ByokBillingSection key={activeOrganizationId ?? 0} />`: Bring your own key: renders only where the organization has it on.

### `Route`

- `if (search.tab === "spend" && !search.deposit && !search.setup) {`: Payment return parameters keep priority over an old Spend bookmark.

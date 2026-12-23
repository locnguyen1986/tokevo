# tokevo-admin/src/stores: tests

## auth-store.test.ts

### `openTab`

One browser tab: its own module instances over the shared localStorage.

## catalog-admin-store.test.ts

### `useCatalogAdminStore`

- `pending.resolve({ model: model(1), offerings: [offering(10, 1)] });`: The read was sent before the write: its pre-write offering is dropped.

## deployment-store.test.ts

### `billing_enabled`

- `getAuthConfig.mockResolvedValueOnce({ auth_mode: "oauth", billing_enabled: false });`: The failure is not cached: the next read asks again and settles it.

# qa/customer-ux: tests

## customer-ux.spec.ts

Explicitly opt in: these identities and organizations belong to the disposable customer UX stack (qa/CUSTOMER_UX.md). Never impersonate users on a deployed environment.

### `Disposable customer journeys`

- `await expect(page.getByRole('heading', { level: 1, name: /^Good (morning|afternoon|evening)/ })).toBeVisibl...`: Home v2: the h1 is a greeting; the glance card links into Analytics for the last 7 days.
- `execFileSync('docker', ['exec', '-i', 'tokevo-customer-ux-api-db-1', 'psql', '-v', 'ON_ERROR_STOP=1', '-U',...`: Identity-only fixture. Tenant grants and platform admission must flow through the actual invitation APIs; there are no RBAC/financial writes.
- `execFileSync('docker', ['exec', 'tokevo-customer-ux-api-db-1', 'psql', '-v', 'ON_ERROR_STOP=1', '-U', 'toke...`: Time travel only this disposable nonfinancial invitation fixture.
- `expect((await request.post(endpoint, { headers, data: payload, timeout: 10000 })).status()).toBe(409);`: Switching navigates away and cancels the browser submission. Also exercise a delayed transport dispatch with that exact captured body.

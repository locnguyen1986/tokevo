# @tokevo/session

Sign-in, the signed-in session and the API client, shared by the customer app (`tokevo-web`) and the
console (`tokevo-admin`). Import one module at a time, for example `@tokevo/session/api-client`.

| Module | What it does |
|---|---|
| `auth-store` | The session: stored per browser, refreshed once for all tabs, impersonation |
| `api-client` | Requests with the session's token; refreshes once on 401 and repeats the request |
| `oauth`, `oauth-callback` | The redirect sign-in (PKCE) and its callback |
| `password-auth` | Email and password, emailed codes, and finding an organization's single sign-on |
| `auth-config`, `password-email-probe` | Which sign-in methods and features the deployment offers |
| `deployment-store` | Whether the deployment ships billing |
| `chunk-reload` | Reloads a tab once when a new release replaced its files |

An application calls `configureSession` in its own `src/stores/auth-store.ts` and imports `useAuth` from
there, so the session always knows which caches to drop when the person changes. The console also names its
own callback address.

```bash
pnpm --filter @tokevo/session test
pnpm --filter @tokevo/session typecheck
```

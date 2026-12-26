# tokevo-admin/src/components

## admin-shell.tsx

### `AdminNavItem`

The console's whole navigation, in one model the rail, the breadcrumbs and the ⌘K palette all read from.

Every entry is platform-scoped: there is no organization area here, because platform standing does not reach inside an organization. To act in one, an operator uses "Impersonate owner" on the Organizations page, which signs them into the customer app as that owner.

### `AdminNavGroup.billing`

Needs the deployment's billing service; hidden where it is absent (Tokevo Lite).

### `CHILD_ICON`

Icons for the Models sub-pages, used by the palette only (the rail shows children as plain text under their parent).

### `visibleAdminNav`

The navigation this deployment can serve. billingEnabled is the server's `billing_enabled` (unknown counts as on); it only ever removes the Billing section, it never grants anything.

### `AdminShell`

- `active: pathname === item.to || (!item.children && isAdminPathActive(pathname, item.to)) || childActive,`: A parent with children is "active" for its own index page only; the child rows carry their own active state.

### `OperatorMenu`

The operator at the foot of the rail: who is signed in, the theme, the exit.

## impersonation-banner.tsx

### `ImpersonationBanner`

The way back out of an impersonation session.

Without it the console's flagship "Impersonate owner" flow is a one-way door: startImpersonation swaps the operator's own tokens for the org owner's, and the next forced admin re-check — SignInGate on mount, or the admin store's visibilitychange refresh — evaluates that owner's standing, correctly finds they are not a platform administrator, and signs the operator out of their own console.

Rendered above the shell rather than inside a page so it is reachable from every route, including any that fail to load as the impersonated user. Styled with the semantic warning token so it follows the theme.

## route-pending.tsx

### `RoutePending`

Shown in place of a route while its code-split chunk (or loader) is still arriving, and only after the router's default pending delay, so a fast navigation keeps the previous page on screen instead of flashing this.

## sign-in-gate.tsx

### `SignInOptions`

What the signed-out gate offers, resolved from /v1/auth-config.

### `Gate`

"unverified": signed in, but the server could not say whether they may enter.

### `SignInGate`

SignInGate is the console's entire authorization story on the client.

It differs from the customer app's guard in one way that matters: there is no partially-admitted state. The customer app signs everyone in and then decides which sections to show; here, a caller who is not a platform administrator is signed OUT and shown a refusal — they never hold a session against this origin at all. That keeps the console's local storage, its cached tokens and its bundle out of the hands of ordinary users, which is the point of serving it from a separate origin in the first place.

The backend remains the boundary: every /v1/admin/\* call is authorized server-side regardless of what this component decides.

- `const needsOptions = !isAuthenticated || gate === "anonymous" || gate === "refused";`: The sign-in options are only drawn while nobody is admitted. A signed-in cold load skips the two configuration requests; a refusal or a sign-out flips this and loads them then (getAuthConfig caches, so it is read once).
- `const { probe: emailProbe, retry: retryEmailProbe } = usePasswordEmail(needsOptions);`: Whether password email works, read apart from the cached auth config whenever the sign-in options are needed. The reset pointer shows only for a confirmed yes; a failed read offers a Retry that asks again.

### `sendCode`

Sign-in mirrors the customer app: the deployment's configured options (identity-provider redirects and/or Tokevo's own email and password form), and the local preview-login when core reports preview_local (sandbox stacks have no identity provider). The admin check below is the same either way.

### `passwordSignIn`

With an authenticator the session arrives from `SecondFactorSignIn`. After a required set-up it is held until the recovery codes are saved: storing it would admit the person and replace the page that shows them.

### `codeSignIn`

- `setSetupRequired(`: An account with an authenticator, or a pending setup step, has to sign in through the identity provider's own page.

### `decide`

- `if (!cancelled) setGate((prev) => (prev === "refused" ? "refused" : "anonymous"));`: Keep a refusal on screen: signing the refused caller out is itself what flips isAuthenticated and re-runs this effect.
- `if (isImpersonating) {`: While impersonating, the session token belongs to the organization's owner, who is deliberately NOT a platform administrator — that is the whole point of the door. Re-deriving admin standing from it asks the wrong identity's question, and because the answer is correctly "no", the branch below would sign the OPERATOR out of their own console and tell them they are not an administrator while they demonstrably are.

  The operator was admitted before they impersonated, and the banner is how they come back. The backend is unaffected either way: every /v1/admin/\* call is still authorized server-side against whichever identity the token actually carries.
- `const isAdmin = await useAdminStore.getState().checkAdminStatus(true);`: force=true: never admit on a cached answer. A revoked administrator must not keep the console for the life of a TTL.
- `setGate("refused");`: Not an administrator: end the session rather than leaving a valid token sitting on this origin. The refusal is recorded FIRST, because logout() flips isAuthenticated, which cancels this run before a later setGate could land, and the re-run would show a plain sign-in page with no explanation.
- `setError(e instanceof Error ? e.message : "Could not verify your access");`: The server did not answer the question. Whoever is signed in stays signed in; a page that is already open stays open.

### `SignInChoices`

- `{emailProbe.status === "ready" && emailProbe.email && (`: Without password email (no SMTP, e.g. Tokevo Lite) there is no

  ```text
  self-service reset to point at; an administrator resets it.
  ```

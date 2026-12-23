# tokevo-admin/src/stores

## admin-store.ts

### `AdminState.checkAdminStatus`

Whether the signed-in person is a platform administrator. Rejects when the server could not be asked: that is not a "no".

### `CACHE_DURATION`

Cache admin status for 15 seconds. Tighter than the original 60s because a freshly demoted admin would otherwise keep seeing the menu item until cache expiry. The visibilitychange + cross-tab storage listeners installed below cover the rest of the gap — returning to a tab or revoking an admin elsewhere force-refreshes before the TTL elapses.

### `INVALIDATE_KEY`

Cross-tab invalidation sentinel. When one tab calls notifyAdminWriteOccurred() (e.g. after the People page grants / revokes admin), every other tab fires the `storage` event for this key and clears + refreshes its own admin store.

### `running`

The check on its way, shared by every caller. Clearing the status forgets it, so an answer about the previous person is never stored.

### `notifyAdminWriteOccurred`

notifyAdminWriteOccurred should be called from any code path that writes through the centralized RBAC engine for the current user (assignAdminRole / revokeAdminRole on the People page, the impersonate flow, etc.). It clears the local Zustand cache AND broadcasts to other open tabs via the localStorage `storage` event so a demoted admin's UI updates everywhere — not just on the tab where the write happened.

Backend already invalidates its own Redis snapshot in rbac.Service — this helper closes the frontend-cache gap on top of that.

- `}`: localStorage can throw on quota / privacy modes; the local tab's clearAdminStatus above is still effective.

### `invalidatorsInstalled`

Wire visibilitychange + cross-tab listeners once on first module load. These fire BEFORE the cache TTL elapses so a demoted admin doesn't keep seeing the Administrator menu item:

- visibilitychange: returning to the tab → a fresh /me check once the cached answer is older than CACHE_DURATION
- storage:          another tab broadcast an invalidation → clear + refresh

The wrapper guard makes the module SSR-safe and idempotent if the store is hot-reloaded.

### `installAdminStatusInvalidators`

- `useAdminStore.getState().checkAdminStatus().catch(() => {});`: Re-check unless the last answer is younger than CACHE_DURATION, so flicking between tabs costs at most one /auth/me per window instead of one per focus. A revoked session still surfaces here (its 401 ends the session) within that window, and the cross-tab broadcast below stays a forced refresh. A request a network blip drops changes nothing.

## auth-store.ts

### `adminCallbackUri`

The callback this console is sent back to, from the origin it is served from. It is not the deployment's `oauth_redirect_uri`: that one is the customer app's, and using it completes the sign-in on the wrong origin, which leaves the console signed out. The address must be registered in Keycloak and in `OAUTH_REDIRECT_URIS_EXTRA`; both refuse any other.

## catalog-admin-store.ts

The Models area's state: the model list and the one model open in the detail page. Every update replaces the object it changes; nothing is mutated in place. A response that arrives after the operator moved to another model, or after an identity change, is dropped.

### `CatalogAdminState.manageProbe`

The manage API's own answer on whether this operator may use the Models area, asked only when the permission projection lacks admin.models.manage: the server stays the authority.

### `CatalogAdminState.loadModel`

Only the newest read writes the page: one superseded by a newer read, a write's result or an identity reset is dropped.

### `CatalogAdminState.applyOfferings`

The new route order of one model's offerings.

### `CatalogAdminState.providerNames`

Provider names by numeric id. The providers list carries only public ids, so a name is learned from an offering on that provider. A provider with no offering yet stays unnamed.

### `askedProviders`

Provider ids already asked about under this identity, so each is looked up once.

### `dropPendingDetailRead`

A write's response is newer than any detail read sent before it: such a read, still in flight, would put the pre-write state back over it. Each apply\* is a successful write's result, so it supersedes the pending read. The status the dropped read set to "loading" goes back to what the page shows.

### `resolveProviderNames`

- `const list = await catalogAdminService.listModels({ provider_id: providerId });`: A model offered on the provider, then that model's offering on it.
- `}`: The id stays as the label; names are presentation only.

## identity-reset.ts

Drop every cache keyed to the signed-in identity.

The customer app also resets its organization store here; this console has none — it never acts inside an organization, so there is no active-org or switcher state to invalidate.

## platform-rbac-store.ts

### `PlatformPermissions`

- `OrgModels: "org.models.manage",`: Org-scoped management permissions. An organization's own admins hold these for their org; the admin surfaces accept either the platform admin.\* permission or the matching org.\* permission.
- `OrgProviders: "org.providers.manage",`: Bring your own key: the org's provider keys, mappings and routing (owner and admin).
- `OrgAgentsManage: "org.agents.manage",`: Agents on service accounts; kept in step with tokevo-web.

### `ROLE_RANK`

Role names the RBAC engine assigns at platform/org scope, ranked so the strongest one the caller holds wins. "owner" collapses onto "admin": the admin surfaces only distinguish admin and member.

### `permissionsFromSnapshot`

Flatten every granted permission across all scope buckets into one set. The admin section nav gates on permission names only (never on the scope they were granted at), and the backend re-authorizes each call per scope.

### `settingsAccess`

A failed or still-pending permission load is not a refusal: only a loaded set that lacks the permission says "permission is required".

### `modelsAccess`

The Models area needs admin.models.manage, as the gateway does for /v1/admin/models/manage. Same states as settingsAccess.

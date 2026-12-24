# tokevo-services/services/core/internal/handlers/people/mebootstrap

## handler.go

### `Handler.directory`

directory appends the login history the platform People page reads. This endpoint is the one place every interactive session passes through, whatever identity provider minted the token, which is why the record is written here rather than in auth.

### `Handler.Bootstrap`

Bootstrap materializes first-login side effects for the authenticated user.

- `if h != nil && h.directory != nil {`: last_login_at above is an overwrite and keeps no history; this appends one. De-duplicated inside a window by the service, because bootstrap fires on every app load and one row per reload would turn "logins" into a page-view counter. Best-effort on purpose: this is the login path, and a directory write must never be why someone cannot sign in.

## org_features.go

### `OrgFeaturesHandler`

OrgFeaturesHandler serves the current user's resolved per-org feature map so the frontend can gate navigation and routes. Kept separate from the bootstrap Handler so wiring stays additive.

### `OrgFeaturesHandler.OrgFeatures`

OrgFeatures returns the active organization's resolved feature map. The org is pinned in the gin context by the auth middleware; a missing/zero org resolves to the default org inside the service.

The organization in the token can be one the caller named in the request when they have none of their own, so a person must be a member of it.

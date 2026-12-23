# tokevo-services/services/core/internal/infra/githubsignals

## client.go

Package githubsignals is the narrow metadata/check adapter described in ADR 0004.

### `New`

New builds the GitHub evidence client. uiOrigin is a provider rather than a captured string because it comes from OAUTH_FRONTEND_URL, a hot-reloadable platform setting: each check render reads the current value, and the https-only sanitization runs per read (sanitizeUIOrigin) instead of once at construction. A nil provider disables run links.

### `sanitizeUIOrigin`

sanitizeUIOrigin keeps the previous constructor-time validation, applied at use: only a clean https origin may be embedded in a check summary link.

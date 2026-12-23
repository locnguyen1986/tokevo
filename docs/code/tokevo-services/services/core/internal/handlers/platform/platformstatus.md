# tokevo-services/services/core/internal/handlers/platform/platformstatus

## handler.go

Package platformstatus serves the deployment status: the full feature view for platform admins and a redacted component summary for anyone.

### `adminMaxAge`

adminMaxAge is how stale a cached snapshot the console accepts; ?refresh=true asks for one no older than adminRefreshMaxAge.

### `publicMaxAge`

publicMaxAge bounds how often anonymous callers can cause probes.

### `Source`

Source produces status snapshots (infra/platformstatus.Collector).

### `Handler`

Handler serves both status routes.

### `NewHandler`

NewHandler builds the handler.

### `Handler.Public`

- `ctx.Header("Cache-Control", "public, max-age=30")`: CORS is the gateway's: it strips upstream CORS headers and answers a status site's origin per CORS_ALLOWED_ORIGINS / GATEWAY_CORS_STRICT.

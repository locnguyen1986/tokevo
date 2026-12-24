# tokevo-services/services/core/internal/handlers/usage/usagereports

## handler.go

Package usagereports is the HTTP surface of the organization monthly usage report (domain/usage/usagereport): an organization's owners and admins list, request and download its reports and set whether last month's report is generated and announced automatically (/v1/admin/active-org/usage-reports\*, /v1/admin/active-org/usage-report-settings).

### `Handler`

Handler serves the report routes.

### `NewHandler`

NewHandler wires the handler.

### `Handler.scope`

scope resolves the active organization and reports whether the feature is on. It writes the error itself. The acting-organization response header is the gateway's to write (it strips any copy an upstream sets), so core does not set it here.

### `Handler.requireOn`

requireOn is scope for every route but the listing.

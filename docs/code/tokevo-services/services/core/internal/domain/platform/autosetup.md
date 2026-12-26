# tokevo-services/services/core/internal/domain/platform/autosetup

## service.go

Package autosetup adds what a new install lacks after its first models: model groups with fallback, a first `tokevo/auto` policy, and a writer for Insights. It adds and never replaces, so it can run again at any time ([ADR-0031](../../../../../../../adr/0031-one-confirmation-sets-up-the-rest.md)).

### `Service.Routing`

A group needs two models, or there is nothing to fall back to. The policy needs a classifier too.

### `Service.Insights`

The internal model an administrator chose, or the server's own writer, stays. Without a writer Insights is still turned on, because it does not need one, and summaries are not.

### `Service.tryAll`

The candidates are tried together, because the gateway gives up on an admin request after 30 seconds and a slow model can take 20. The cheapest one that wrote is used.

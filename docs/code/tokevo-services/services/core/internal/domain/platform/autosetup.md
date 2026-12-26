# tokevo-services/services/core/internal/domain/platform/autosetup

## service.go

Package autosetup adds what a new install lacks after its first models: model groups with fallback, a first `tokevo/auto` policy, and a writer for Insights. It adds and never replaces, so it can run again at any time ([ADR-0031](../../../../../../../adr/0031-one-confirmation-sets-up-the-rest.md)).

### `writerTimeout`

Five tries of this length still end inside the client's 90 seconds in all but the worst case.

### `Service.Routing`

A group needs two models, or there is nothing to fall back to. The policy needs a classifier too.

### `Service.Insights`

The internal model an administrator chose, or the server's own writer, stays. Without a writer Insights is still turned on, because it does not need one, and summaries are not.

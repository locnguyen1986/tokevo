# tokevo-services/services/core/internal/handlers/routing/orgcredentials

## handler.go

Package orgcredentials is the HTTP surface of bring your own key (domain/routing/orgcredential): an organization's owners and admins manage the organization's own provider keys, the models each key serves and the internal prices those requests are metered at; any member can see which models the org's keys serve; platform admins set the per-org policy.

It reaches providers only through the domain's side-effect-free prober — never the inference layer — so it generates nothing and needs no billing route classification. Secrets come in on create and rotate and never go out.

### `Handler`

Handler serves the routes.

### `NewHandler`

NewHandler wires the handler. audit may be nil.

### `decimalSum`

decimalSum adds decimal strings for a roll-up.

### `credentialDTO.UpstreamHeaders`

UpstreamHeaders are the key's configured extra headers, for its own organization's key managers. The platform view omits the values (they can be account identifiers) and keeps UpstreamHeaderNames.

### `headerNamesOf`

headerNamesOf is a header set's names, sorted; never nil, so the JSON is [].

### `detailDTO.KeyFingerprint`

KeyFingerprint is a short, non-reversible hash of the stored secret: it tells two stored keys apart, and changes on rotation. Never the secret.

### `Handler.List`

List is GET /v1/admin/active-org/provider-credentials.

### `Handler.Discover`

Discover is POST /v1/admin/active-org/provider-credentials/discover: test a pasted key and propose the template mapping. Stores nothing.

### `createRequest.UpstreamHeaders`

UpstreamHeaders are sent with this key on every call, e.g. {"anthropic-workspace-id": "wrkspc_..."}.

### `Handler.Create`

Create is POST /v1/admin/active-org/provider-credentials.

### `Handler.Get`

Get is GET /v1/admin/active-org/provider-credentials/:credId.

### `updateRequest.UpstreamHeaders`

UpstreamHeaders replaces the key's whole set when present; {} clears it.

### `Handler.Update`

Update is PATCH /v1/admin/active-org/provider-credentials/:credId.

### `Handler.Rotate`

Rotate is POST /v1/admin/active-org/provider-credentials/:credId/rotate.

### `Handler.Test`

Test is POST /v1/admin/active-org/provider-credentials/:credId/test.

### `Handler.ReplaceModels`

ReplaceModels is PUT /v1/admin/active-org/provider-credentials/:credId/models.

### `Handler.Delete`

Delete is DELETE /v1/admin/active-org/provider-credentials/:credId.

### `Handler.GetSettings`

GetSettings is GET /v1/admin/active-org/provider-credentials/settings.

### `Handler.UpdateSettings`

UpdateSettings is PUT /v1/admin/active-org/provider-credentials/settings.

### `Handler.Templates`

Templates is GET /v1/admin/active-org/byok-templates.

### `Handler.Prices`

Prices is GET /v1/admin/active-org/model-prices.

### `Handler.PreviewPrice`

PreviewPrice is GET /v1/admin/active-org/model-prices/preview.

### `Handler.SetPrice`

SetPrice is PUT /v1/admin/active-org/model-prices.

### `Handler.ClearPrice`

ClearPrice is DELETE /v1/admin/active-org/model-prices?model=\<id>.

### `Handler.BulkDiscount`

BulkDiscount is POST /v1/admin/active-org/model-prices/bulk-discount.

### `Handler.Usage`

Usage is GET /v1/admin/active-org/byok/usage?days=N.

### `Handler.MemberModels`

MemberModels is GET /v1/me/org-provider-models.

### `Handler.PlatformOrganizations`

PlatformOrganizations is GET /v1/admin/byok/organizations.

### `Handler.BudgetSplit`

BudgetSplit is GET /v1/admin/active-org/byok/budget-usage.

### `Handler.PlatformGet`

PlatformGet is GET /v1/admin/organizations/:id/byok.

- `dto.UpstreamHeaders = nil`: Platform standing does not read an organization's configuration values: the names say a header is set, the values stay with the org.

### `Handler.PlatformUpdate`

PlatformUpdate is PUT /v1/admin/organizations/:id/byok.

### `Handler.PlatformDelete`

PlatformDelete is DELETE /v1/admin/organizations/:id/byok/credentials/:credId: a platform admin removes an organization's stored key, whether or not BYOK is still on for it.

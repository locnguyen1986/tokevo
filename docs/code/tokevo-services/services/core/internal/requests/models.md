# tokevo-services/services/core/internal/requests/models

## catalog_admin.go

The requests of the catalog admin area, /v1/admin/models/manage. Every write carries a reason, recorded on the version it writes and in the audit log. Prices use the Pricing shape: {"lines": [{"unit", "amount_micro_usd", "currency"}]}.

### `CatalogModelAttributes`

CatalogModelAttributes are a model's editable attributes. An absent field is left unchanged (on create, at its default).

## model.go

### `AddProviderRequest.GetEndpointList`

GetEndpointList resolves endpoints with precedence: explicit endpoints array > URL/base_url fields.

### `UpdateProviderRequest.GetEndpointList`

GetEndpointList resolves endpoints for update request. The second return indicates whether endpoints were provided.

### `BulkEnableModelsRequest.Normalize`

Normalize removes duplicates and trims whitespace from model keys

### `BulkToggleCatalogsRequest.Normalize`

Normalize removes duplicates and trims whitespace from catalog IDs and model keys

### `trimWhitespace`

trimWhitespace is a helper function to trim whitespace

- `result := ""`: Trim leading and trailing whitespace
- `for start <= end && (input[start] == ' ' || input[start] == '\t' || input[start] == '\n' || input[start] ==...`: Find first non-space character
- `for end >= start && (input[end] == ' ' || input[end] == '\t' || input[end] == '\n' || input[end] == '\r') {`: Find last non-space character

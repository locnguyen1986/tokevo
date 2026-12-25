# tokevo-services/services/core/internal/infra/langfuse

## client.go

Reads Langfuse's observations API version 2 for capture.Importer.

### `Client`

The address and the key come from an organization administrator, so nothing here is trusted. The dialer checks the resolved address of every connection, which also stops DNS rebinding. There is no proxy, because a proxy would resolve the name itself. A redirect is returned as it is and refused, so the key never goes to a second host.

### `maxResponseBytes`

Above Langfuse's own cap of 5 MB. A larger answer counts as too large, and the importer asks for fewer rows.

### `Client.Observations`

Both documented ways to sign in are supported: Langfuse's API reference names HTTP Basic, and its public API page names a bearer token with a project id. The transport error is not passed on, since it can hold the address that was dialled.

### `parse`

One row that cannot be read is counted and does not fail the page. An answer without `data` or `meta` is not Langfuse.

### `refusal`

Self-hosted Langfuse 3 answers 404 here, since it has no version 2 of this API.

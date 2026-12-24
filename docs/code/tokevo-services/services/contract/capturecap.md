# tokevo-services/services/contract/capturecap

## capturecap.go

Package capturecap is an agent's own data-capture ceiling (auth service_accounts.capture_mode). It travels from auth through the gateway's delegation JWT (tokevo.principal.capture_cap) to core, where it can only LOWER what the organization's capture policy would record: Off records nothing, MetadataOnly keeps no prompt or response content, Inherit leaves the organization's decision alone. No request header or tag can raise it.

### `Cap`

Cap is one agent's capture ceiling.

### `Inherit`

Inherit follows the organization's capture policy. It is the column default and is never minted: an absent claim means Inherit.

### `MetadataOnly`

MetadataOnly keeps identity, model, tags, tokens, timing and status, but no prompt or response content, even when the organization records full.

### `Off`

Off records nothing about the agent's requests.

### `Parse`

Parse reads a stored or requested value. An empty string is Inherit; any other unknown value is refused.

### `Cap.OrInherit`

OrInherit is the stored value for a ceiling: the zero value is the column default, inherit.

### `Cap.Stored`

Stored is the column value for a ceiling: OrInherit as text.

### `Cap.Claim`

Claim is the value minted into the delegation JWT: empty for Inherit, so a token for an agent that lowers nothing carries no claim at all.

### `FromClaim`

FromClaim reads a verified claim. An unknown value (version skew, or a newer minter) resolves to Off: a ceiling that cannot be understood must not be read as "record everything".

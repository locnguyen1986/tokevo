# tokevo-services/services/core/internal/domain/routing/credentialsource

## credential.go

Package credentialsource names WHICH secret core puts on an upstream inference request, and how.

It exists so the inference layer (infra/inference) can accept a credential from somewhere other than the provider row without importing the domain that chose it. The Claude Pool (domain/routing/claudepool) is the first alternative source; the provider's own API key is the default and the fallback.

A credential is a request-scoped value: decrypted for one call, held in memory, never logged, never persisted, never returned to a client.

### `Scheme`

Scheme is the HTTP authentication shape the upstream expects for a secret.

### `SchemeAPIKey`

SchemeAPIKey is the provider's native key header — X-API-Key for Anthropic, api-key for Azure, Authorization: Bearer for OpenAI-shaped providers. The per-kind switch in infra/inference decides the header.

### `SchemeBearer`

SchemeBearer is Authorization: Bearer \<secret>, regardless of provider kind. A Claude subscription setup-token is accepted by api.anthropic.com only in this form (the x-api-key form answers 401 "API key is invalid").

### `Source`

Source records where the secret came from. It is written to token_usage.credential_source so a charge can be attributed to the credential that served it, and so finance can split pooled from provider-key spend.

### `SourceOrgKey`

SourceOrgKey is the organization's own provider key (bring your own key, domain/routing/orgcredential): metered at the org's internal price, never charged to its wallet.

### `SourceOrgKeyFallback`

SourceOrgKeyFallback marks a platform-served row whose request was first sent through the org's key and fell back after that key failed.

### `Credential`

Credential is a resolved upstream secret plus the facts the request path needs about it.

### `Credential.Secret`

Secret is the plaintext. It is deliberately not a Stringer and carries no JSON tags: nothing should ever render it.

### `Credential.PoolCredentialID`

PoolCredentialID is claude_pool_credentials.id when Source == SourcePool; nil otherwise. Written to token_usage.pool_credential_id.

### `Credential.OrgCredentialID`

OrgCredentialID is org_provider_credentials.id when Source == SourceOrgKey; nil otherwise. Written to token_usage.org_credential_id.

### `Credential.AccountFingerprint`

AccountFingerprint groups credentials that share an upstream account (and therefore its rate limits). Empty when unknown.

### `Credential.Headers`

Headers are the extra upstream headers configured beside this secret (see headers.go): the provider row's for its own key, the organization credential's for an org key, none for a pooled account. Canonical names; the forward sets them over any caller value of the same name.

### `ProviderKey`

ProviderKey is the default credential: the provider row's own API key in its native scheme. An empty secret is legal (a provider with no key configured, or the literal "none") and is passed through unchanged to the per-kind switch. It carries no upstream headers; ProviderKeyWithHeaders adds the row's.

### `ProviderKeyWithHeaders`

ProviderKeyWithHeaders is ProviderKey plus the provider row's configured upstream headers, which belong to that key.

### `Credential.IsPool`

IsPool reports whether the credential was served from the pool.

### `Credential.IsOrgKey`

IsOrgKey reports whether the credential is an organization's own key.

### `SourceOf`

SourceOf returns the source label for a possibly-nil credential: nil means the provider key path was taken.

## headers.go

Upstream headers are extra request headers an administrator configures on a credential's owner (a platform provider row, or an organization's own key), for an upstream that wants more than the key: Anthropic's anthropic-workspace-id, an OpenAI-Organization, a gateway's routing header.

They travel WITH THE CREDENTIAL, never with the provider kind: a platform provider's headers go only with that provider's own key, an organization's only with its key, and a pooled account's request carries none. So a header that names something the key's account owns (a workspace, an organization) never reaches the upstream beside another account's key.

They are configuration, not secrets: they are stored in plain text and returned to the administrators who can edit them. Anything that authenticates belongs in the key, which is why the auth headers are refused.

### `MaxUpstreamHeaders`

Limits on a credential's upstream headers.

### `reservedUpstreamHeaders`

reservedUpstreamHeaders are names an administrator may not set: the credential headers core writes itself, the framing headers the forward owns, hop-by-hop headers, and the caller-identity families core strips.

### `reservedUpstreamHeaderPrefixes`

reservedUpstreamHeaderPrefixes are families no configured header may enter: Tokevo's own request metadata and the gateway → core authorization family.

### `UpstreamHeaderError`

UpstreamHeaderError is a validation failure, worded for the administrator who sent the headers.

### `NormalizeUpstreamHeaders`

NormalizeUpstreamHeaders validates a configured header set and returns it with canonical names and trimmed values. An empty set (or nil) is nil: no extra headers. A blank value is refused rather than dropped, so a typo does not silently configure nothing.

### `IsReservedUpstreamHeader`

IsReservedUpstreamHeader reports whether a header name may never be configured. The name is compared canonically.

### `ApplyUpstreamHeaders`

ApplyUpstreamHeaders sets each configured header on an outgoing request, replacing any value the caller sent under the same name: the credential's owner decides, for example, which workspace its key bills. A reserved name that somehow reached storage is skipped, never written.

### `CloneUpstreamHeaders`

CloneUpstreamHeaders copies a header set so a request-scoped credential can never alias a cached row's map.

### `validHeaderName`

validHeaderName is RFC 9110's token: visible ASCII except separators.

### `validHeaderValue`

validHeaderValue refuses control characters (CR and LF above all, which would split the request) and non-ASCII bytes.

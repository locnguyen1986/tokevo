# tokevo-services/services/core/internal/domain/content/websearch

## errors.go

### `ErrorKind`

ErrorKind classifies what went wrong, so the handler can pick the status and the settlement can decide whether anything is charged (nothing ever is for an error: every kind below is released uncharged).

### `KindInvalidRequest`

KindInvalidRequest is a request the provider cannot honour as asked: a filter it does not support, an unknown provider option, a query too long for it. 400.

### `KindRateLimited`

KindRateLimited is the provider's own 429.

### `KindFetchFailed`

KindFetchFailed is a page the provider could not fetch or extract. 422.

### `KindUpstream`

KindUpstream is every other provider failure: unreachable, timed out, 5xx, or our credentials or balance refused. 502.

### `KindBillingUnavailable`

KindBillingUnavailable is a call billing could not record, so no provider was asked. 503.

### `Error`

Error is a provider call that did not produce an answer.

### `Error.Message`

Message is safe to show the caller: it never carries the API key or the provider's raw body beyond its own error message.

### `Error.Status`

Status is the provider's HTTP status, 0 when none was received.

### `Errorf`

Errorf builds an Error.

### `AsError`

AsError returns err as an \*Error, wrapping anything else as upstream.

### `ErrUnavailable`

Selection errors: the caller named no usable provider.

ErrUnavailable means no provider is the default for the capability (or none is active). 503.

### `ProviderError`

ProviderError is a `provider` value that names nothing usable. 400.

## service.go

### `ProviderSource`

ProviderSource lists the active web search providers and resolves their keys. domainmodel.ProviderService implements it.

### `Service`

Service selects the provider for a call.

### `NewService`

NewService is the DI constructor.

### `Selected`

Selected is the provider one call goes to, with everything the call needs.

### `Selected.PublicName`

PublicName is what the response's `provider` field says: the provider's public id, which is also what a caller passes to choose it.

### `Selected.ModelKey`

ModelKey is the usage and billing key of a call: the engine and what was done, e.g. "exa/web_search". It is not a catalog model.

### `KindSlug`

KindSlug is the short engine name of a provider kind, which a caller may also pass as `provider` when exactly one such provider exists.

### `Service.Select`

Select picks the provider for capability. name is the caller's `provider` field: empty takes the default; otherwise a provider public id, or an engine name (serper, exa, deepseek) when exactly one active provider of that engine supports the capability. There is no fallback: a named provider that cannot serve the call is an error, never a silent switch to another.

- `log.Warn().Err(err).Str("provider", p.PublicID).Msg("[websearch] skipping a provider whose settings do not ...`: Saved settings are validated, so this is a row edited outside the console. It cannot be priced, so it is never served.

## types.go

Package websearch serves POST /v1/web_search and POST /v1/web_fetch: one Tokevo request shape, answered by whichever web search provider (Serper, Exa, DeepSeek) the caller names or the console marks as the default.

These are standalone API calls a client makes on purpose. Nothing here touches a model request: Anthropic's web_search / web_fetch server tools on /v1/messages are still forwarded to the provider as declared, and Tokevo runs no tool loop of its own.

The domain owns the request and response shapes, provider selection and the URL rules; infra/websearch owns one adapter per provider kind.

### `SearchQuery`

SearchQuery is a search after validation, in the provider-neutral shape.

### `SearchQuery.ProviderOptions`

ProviderOptions is passed to the one adapter that serves the call; each adapter refuses keys it does not know.

### `SearchQuery.Mode`

Mode is the provider's configured search mode (Exa's type). It is set from the provider's settings, never from the caller, because it sets the price.

### `SearchResults`

SearchResults is what an adapter found.

### `FetchQuery`

FetchQuery is a fetch after validation.

### `FetchedPage`

FetchedPage is one fetched page, as Markdown or plain text.

### `Endpoint`

Endpoint is where and how to reach one configured provider.

### `Client`

Client is one provider kind's adapter.

### `Clients`

Clients finds the adapter of a provider kind.

### `HostGuard`

HostGuard decides whether a fetch may name a host: it refuses hosts that resolve to private, loopback, link-local or otherwise internal addresses. The provider does the fetching, but a fetch must not become a way to probe internal names through it.

## validate.go

### `MaxQueryChars`

Request bounds that hold whatever the provider.

### `NormalizeDomain`

NormalizeDomain checks one include/exclude domain and returns it lower-case. It takes a bare host ("github.com"), optionally with a leading "\*." or a path ("github.com/janhq"); a scheme is stripped. Anything else is refused.

### `ParseDate`

ParseDate reads a published_after / published_before value: a date (2026-01-31) or an RFC 3339 time. The result is in UTC.

### `blockedHostSuffixes`

blockedHostSuffixes are names that only mean something inside a network.

### `ValidateFetchURL`

ValidateFetchURL checks a fetch target before any lookup: an absolute HTTP or HTTPS URL with a public-looking host and no credentials. The DNS half of the check is HostGuard's.

### `cgnat`

cgnat is RFC 6598 shared address space, which net.IP.IsPrivate omits.

### `IsPublicIP`

IsPublicIP reports whether ip is a globally routable unicast address.

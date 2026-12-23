# tokevo-services/services/core/internal/handlers/inference/byokroute

## byokroute.go

Package byokroute is the request-path glue between the three generation dialects (chat, messages, responses) and bring your own key (domain/routing/orgcredential): look the organization's own key up for the resolved model, turn the platform admission into an org-key one, and decide after the forward whether a key that could not serve falls back to Tokevo capacity.

It lives in one place for the reason passthrough.Admission does: three copies of one money decision drift, and the copy that drifts is the one nobody notices.

### `CredentialSourceHeader`

CredentialSourceHeader tells a debugging client which credential served the request (never the credential itself or its id). The messages dialect sets the same header for the Claude Pool.

### `ErrorType`

ErrorType is the error type a client receives when the org key could not serve and fallback is not allowed.

### `UnavailableMessage`

UnavailableMessage is the client-facing explanation for ErrorType.

### `Router`

Router is the slice of orgcredential.Service the request path uses.

### `OrgID`

OrgID is the organization the request is for: the usage-limit subject's when one was resolved, otherwise the authenticated principal's. Both come from the gin context, never from a header.

### `PreferCredential`

PreferCredential asks Lookup to try one org key first: a Responses request continuing a response that key minted (previous_response_id) must reach the upstream account that holds it.

### `CatalogID`

CatalogID normalizes a Messages-dialect model the way the messages resolver does ("claude-x" → "anthropic/claude-x") for a model Tokevo has no route for, so the org key is looked up under the catalog id its mapping uses.

### `Lookup`

Lookup returns the org-key route for the request, or nil. unavailable says the organization's keys map the model, none can serve it, and its settings forbid Tokevo serving it instead: the caller answers 503 ErrorType. Any other error is logged and read as "no route": BYOK must never take a working platform route down with it.

- `start := time.Now()`: The byok_route admission stage.
- `if err != nil {`: Any other error reaches here only for an organization whose keys may fall back: Route answers ErrNoServableKey (above) for one that must not (org_only, fallback off, a pinned key), from a set read from the database rather than learned from traffic (orgcredential.strictSet).
- `route.MayFallBack = route.Fallback && platformRoutable && !r.PinnedForKind(ctx, route.OrganizationID, route...`: Decided once, before the forward: it sets which answers are handed back (Configure) and what happens to them (After).

### `Configure`

Configure turns the dialect's platform admission into the org-key one: the template endpoint, the org secret, the mapped upstream id, the internal price, no rotation, every rejection handed back.

- `return true`: served again on Tokevo capacity
- `return status == http.StatusUnauthorized`: No fallback: a 401 becomes 503 byok_key_unavailable, because relaying it would read as the client's own Tokevo key being rejected. A 403, 429 or 5xx reaches the client as the provider sent it, Retry-After and message included.

### `Verdict`

Verdict is what the dialect does after an org-key forward.

### `Served`

Served: the org key's answer (success or an ordinary error) reached the client, or the forward failed for a reason unrelated to the key.

### `FallBack`

FallBack: the key could not serve; run the platform path now, as a fresh, charged admission.

### `Unavailable`

Unavailable: the key could not serve and fallback is not allowed; answer 503 with ErrorType.

### `After`

After reads the forward's error against the fallback decision Lookup made.

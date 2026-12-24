# tokevo-services/services/core/internal/domain/routing/claudepool

## affinity.go

Credential affinity.

Anthropic caches prompt prefixes per account, so the pool keeps a session on the credential it last used. The key used to be `userID|model` in one core process's memory: two sessions of one user competed for one slot, and N replicas split one session's turns across accounts. It is now HMAC(secret, org ‖ user ‖ model ‖ session) (domain/routing/sessionrouting), held in an AffinityStore that every replica shares when Redis is configured.

INVARIANT: an affinity hit only REORDERS candidates that already passed Credential.Selectable. It never adds one, so a disabled, rate-limited or over-ceiling credential can never be chosen through affinity (Begin).

### `AffinityStore`

AffinityStore holds session → credential id for a TTL. Implementations must be safe for concurrent use and must never fail the request: a store that cannot answer reports a miss, and a write it cannot make is dropped.

### `MemoryAffinityStore`

MemoryAffinityStore is the per-process store: the default, and the fallback the Redis store uses when Redis cannot answer.

### `NewMemoryAffinityStore`

NewMemoryAffinityStore returns an empty per-process store.

### `maxMemoryAffinityEntries`

maxMemoryAffinityEntries triggers an opportunistic sweep of expired entries, keeping the map bounded without a background goroutine.

### `MemoryAffinityStore.SetClock`

SetClock replaces the clock (tests).

### `legacyAffinityKey`

legacyAffinityKey is the session-less key, for a caller that has no request session to offer (the Insights summarizer): per (user, model), in this process's key space. The "u:" prefix keeps it out of the hex key space the hashed keys use.

### `reorderByAffinity`

reorderByAffinity moves the credential affinity names to the front of candidates, when it is one of them. candidates are the Selectable rows; an id that is not among them is ignored, so affinity cannot admit a credential selection refused.

## discovery.go

### `NativeModel`

NativeModel contains public upstream metadata, never credentials.

### `ModelDiscoverer`

ModelDiscoverer is implemented by the server-side Anthropic client.

### `Service.DiscoverSharedModels`

DiscoverSharedModels uses only active, shared credentials of the configured organization. Private member credentials must never publish global routes. Discovery failures do not revoke credentials or consume inference affinity.

## entity.go

Package claudepool is the Claude Pool: Claude subscription setup-tokens that a platform admin registers for an organization, which core then uses as the upstream credential for that org's Anthropic traffic.

The pool is a CREDENTIAL SOURCE, not a product path. It decides only which secret goes on the upstream request (see domain/routing/credentialsource). Provider resolution, billing admission, the execution id, the usage row, pricing, settlement and the usage limits are the same code the provider-key path runs, so a pooled generation is metered and charged exactly like an API-key one.

This package deliberately does not import HTTP or database packages (R1). It defines Repository, Cipher and TokenValidator; infra implements them.

An earlier pool design shipped raw tokens to clients and could not meter what they did. Nothing here hands a token to a client: the secret is decrypted per request, used once, and never rendered.

### `ClaudeCodeIdentity`

ClaudeCodeIdentity is the classic Claude Code first system block. Its use with subscription-token Sonnet/Opus traffic was verified live 2026-09-02; missing identity then produced an immediate shape-related 429. Current print mode also uses ClaudeAgentSDKIdentity below. Upstream access stays authoritative.

The pool therefore serves requests that already carry the block (and Haiku requests) and hands everything else to the provider key. It never writes the block into a request: Tokevo forwards bodies as received.

### `ClaudeAgentSDKIdentity`

Claude Code 2.1.263 and 2.1.282 use this exact first block in print/Agent SDK mode (tokevo-cli/tests/native_claude_smoke.py). Recognize the client without rewriting or injecting its system prompt.

### `TokenTypeSetupToken`

Token types the pool stores. Session credentials and Claude Code auth.json files (refresh chains) are deliberately not admitted: core will not hold a refresh token, and the legacy rows of those types are dropped rather than copied.

### `StatusInvalid`

StatusInvalid is set by the request path when the upstream rejected the credential outright (401/403). An admin resolves it by revoking and registering a fresh setup-token.

### `CredentialOrder`

CredentialOrder is the admin's answer to "pool or provider key first".

### `OrgSettings`

OrgSettings is one organization's pool configuration. A missing row means the pool is OFF for that org — the default, with no polarity trap.

### `DefaultSettings`

DefaultSettings is what an org with no row resolves to.

### `Credential`

Credential is one registered secret. Secret is populated only on the request path, after decryption, and only for the credential actually selected.

### `Credential.Shared`

UserID is an optional owner hint: when the admin registered the token on behalf of a member, that member's own requests prefer it. Nil for a shared org credential. Shared makes the credential selectable by every member of the org. A non-shared credential serves only requests of its UserID (rows copied from the earlier pool keep the flag).

### `Credential.TokenHint`

TokenHint is the last four characters — the only part of the token an API response ever carries.

### `Credential.Util5h`

Util5h / Util7d are Anthropic's own utilization figures for the account, read from anthropic-ratelimit-unified-\* on the last successful response. They stand in for any hard-coded requests-per-hour guess.

### `Credential.Secret`

Secret is the decrypted token. In-memory only.

### `Credential.Selectable`

Selectable reports whether the credential may serve a request right now.

### `RequestShape`

RequestShape is the read-only view of a request the selector needs.

### `RequestShape.Model`

Model is the public model id the caller asked for (affinity key).

### `RequestShape.UpstreamModel`

UpstreamModel is the provider's own model id the request will carry. The Haiku check reads THIS one: a public alias containing "haiku" that maps to a Sonnet upstream must still get the identity block.

### `RequestShape.FirstSystemBlock`

FirstSystemBlock is the text of the first system block (or the whole string system prompt). Empty when the request has no system prompt.

### `RequestShape.HasIdentityBlock`

HasIdentityBlock reports whether the shape already passes Anthropic's Claude Code check.

- `return s.FirstSystemBlock == ClaudeCodeIdentity || s.FirstSystemBlock == ClaudeAgentSDKIdentity`: Exact, not trimmed: Anthropic compares the block verbatim, so a padded copy would pass here and still be shape-rejected upstream.

### `RequestShape.haikuModel`

haikuModel is the model id the Haiku exemption is decided on.

### `IsHaikuModel`

IsHaikuModel reports whether the model id is a Haiku-class id, which Anthropic serves on a subscription token without the identity block.

### `IsClaudeModel`

IsClaudeModel reports whether the id names an Anthropic Claude model. The pool stores Anthropic subscription tokens, which only serve Claude traffic: a non-Claude model on an anthropic-kind provider (the in-cluster CLI proxy exposes Gemini, GPT and DeepSeek through one provider row) must use the provider key, not a pooled token the upstream will route to its Claude account and then reject.

### `RequestShape.modelID`

modelID is the id the Claude-only check reads: the upstream model when the handler resolved one, else the public id.

### `Observation`

Observation is what the request path learned from one upstream response on a pooled credential.

### `Observation.RetryAfter`

RetryAfter is the upstream's retry-after, when it sent one. A 429 WITHOUT retry-after and with body message "Error" is a shape rejection (the identity block was missing), not a rate limit — see IsShapeRejection.

### `Observation.IsShapeRejection`

IsShapeRejection identifies Anthropic's "not Claude Code" answer: a 429 with no retry-after whose body message is the bare word "Error". It must not mark the credential rate-limited — the account is fine, the request shape is not.

### `Observation.IsCredentialRejection`

IsCredentialRejection reports whether the upstream rejected the CREDENTIAL: 401/403 (invalid) or a real 429 (exhausted). These are the only outcomes the request path retries on another credential, because none of them produced a generation the customer could be charged for.

### `UsageSummary`

UsageSummary is the pool's share of an org's token_usage over a window.

### `UsageSummary.CostUSD`

- `CostUSD  string`: decimal string; money is never a float on the wire

### `Summary`

Summary is what the admin console shows for one org.

### `Summary.Today`

Today is pooled usage since local midnight UTC; the console labels it as such.

### `Summary.PerCredentialToday`

PerCredentialToday keys UsageSummary by credential id.

## repository.go

### `Repository`

Repository is the pool's persistence port. Implemented by infra/database/repository/routing/claudepoolrepo.

### `Repository.GetOrgSettings`

GetOrgSettings returns (nil, nil) when the org has no row — the pool is off for it.

### `Repository.ListCredentials`

ListCredentials returns every non-revoked credential of the org, newest first, with Ciphertext populated (the service never returns it upward).

### `Repository.ListSelectable`

ListSelectable returns the org's ACTIVE credentials the given user may use (shared rows, plus rows whose owner hint is that user), ordered: the user's own rows first, then least recently used. Rate-limit and utilization filtering happens in Go via Credential.Selectable so the rule lives in one place.

### `Repository.SetStatus`

SetStatus applies a transition in ONE statement guarded by the terminal rule (a revoked row never changes again) and returns ErrCredentialGone when no row matched — so a resume racing a revoke cannot resurrect it.

### `Repository.MarkRateLimited`

MarkRateLimited sets rate_limited_until on the credential AND on every active credential sharing its account fingerprint in the org — they share the account's limits.

### `Repository.MarkInvalid`

MarkInvalid flips the credential to StatusInvalid.

### `Repository.RecordUse`

RecordUse stores the utilization headers and last_used_at.

### `Repository.ListForRekey`

ListForRekey returns credentials whose key_id is one of decryptable but is not currentKeyID, excluding revoked and invalid rows. Rows under an unknown key id (written by a newer deployment) are never selected, and a row the sweep marked invalid (undecryptable) is not re-selected, so a batch of bad rows cannot starve later ones.

### `Repository.UpdateCiphertext`

UpdateCiphertext re-seals the token of a credential read as previous. It answers false and changes nothing when the stored token is no longer that one (it was refreshed or replaced meanwhile).

### `Repository.PooledUsageSince`

PooledUsageSince aggregates token_usage rows with credential_source = 'pool' for the org since the given instant, total and per credential.

### `Cipher`

Cipher encrypts pool secrets at rest. Implemented by infra/claudepool.

keyID names the key that produced a ciphertext so rotation is a data migration (the rekey job) rather than a flag day. The reserved id LegacyKeyID names the earlier pool scheme (AES-GCM under MODEL_PROVIDER_SECRET with the pad/truncate derivation), decryptable only, so those copied rows keep working until the rekey job has visited them.

### `Cipher.DecryptableKeyIDs`

DecryptableKeyIDs lists every key id Decrypt can open right now. Rekey selects only rows under a non-current member of this list.

### `LegacyKeyID`

LegacyKeyID marks rows copied from pool_contributions from the earlier pool_contributions table.

### `AAD`

AAD binds a ciphertext to the organization it was registered for, so a row moved between orgs by hand fails to decrypt rather than serving the wrong tenant. Rows under LegacyKeyID carry no AAD (the old scheme had none).

### `TokenValidator`

TokenValidator proves a token is live before it is stored. Implemented by infra/claudepool with one cheap count_tokens call against Anthropic.

### `ValidationResult`

ValidationResult is what the validator learned.

### `ValidationResult.AccountFingerprint`

AccountFingerprint is derived from anthropic-organization-id so two tokens of one account share a backoff. Empty when the header was absent.

### `ErrCredentialGone`

ErrCredentialGone is returned by SetStatus when the row does not exist for the org or has already reached the terminal revoked state.

## service.go

### `Config`

Config is the platform-level pool configuration, from env.

### `Config.PlatformEnabled`

PlatformEnabled is TOKEVO_CLAUDE_POOL_ENABLED. Off means the pool does not exist: the selector is never consulted and the admin API answers 404.

### `Config.UtilizationCeiling`

UtilizationCeiling skips a credential whose last observed five-hour utilization is at or above this fraction while its window is open. 0 disables the check.

### `Config.AffinityTTL`

AffinityTTL keeps one session (org, user, model and the request's routing session key) on the same credential for this long, so Anthropic's per-account prompt cache keeps hitting.

### `Config.AffinityStore`

AffinityStore holds the affinity. Nil is a per-process store; the runtime passes a Redis-backed one when REDIS_URL is set, so every core replica keeps a session on the same credential.

### `Config.DefaultRateLimitBackoff`

DefaultRateLimitBackoff is used for a real 429 that carried no retry-after.

### `Config.AllowedHosts`

AllowedHosts are the only hosts a pooled secret may be sent to (HTTPS only). Default: api.anthropic.com. A provider kind is a label an admin can attach to any URL; this is the actual release gate.

### `Config.MaxRetries`

MaxRetries caps how many times one request may fall through the credential order after a rejection. Default 2.

### `Service`

Service owns the admin operations and the request-path selector.

### `NewService`

NewService wires the pool. validator may be nil, in which case tokens are stored after a shape check only (tests, offline dev stacks).

### `Service.PlatformEnabled`

PlatformEnabled reports the env switch.

### `Service.Settings`

Settings returns the org's effective settings (defaults when no row).

### `SettingsInput`

SettingsInput is the admin's enable/disable + policy write.

### `Service.UpdateSettings`

UpdateSettings writes the org's pool policy. Enabling requires the platform switch; the policy fields fall back to the defaults when empty.

### `AddCredentialInput`

AddCredentialInput is the admin's registration.

### `AddCredentialInput.UserID`

UserID optionally names the member whose own requests should prefer this credential (the token's owner). Nil for a shared org credential.

### `AddCredentialInput.Shared`

Shared makes the credential usable by every member. nil defaults to true; false requires UserID and limits it to that member.

### `Service.AddCredential`

AddCredential validates, encrypts and stores a token. The plaintext is never persisted or returned; the response carries alias, hint and status.

### `classifyToken`

classifyToken accepts a Claude setup-token (sk-ant-oat…) or an Anthropic API key (sk-ant-api…) and refuses anything else, including Claude Code session JSON — the pool does not store refresh chains.

### `Service.ListCredentials`

ListCredentials returns the org's credentials with ciphertext stripped.

### `ActionPause`

Credential actions an admin may take.

### `Service.SetCredentialStatus`

SetCredentialStatus applies pause / resume / revoke with the allowed transitions. Revoked is terminal; resume brings paused OR invalid back to active (invalid is resumable because the upstream verdict may have been an outage — the next request re-tests it).

### `Service.Summary`

Summary is the admin console's per-org view.

### `Service.canOpen`

canOpen reports whether the configured cipher holds a key for keyID.

### `Service.Rekey`

Rekey re-encrypts up to limit credentials that are not under the current key. It is the rotation path, and the path that retires LegacyKeyID rows copied by the schema. Returns how many rows were rewritten.

- `log.Error().Err(derr).Int64("credential_id", r.ID).Str("key_id", r.KeyID).`: NOT invalidated. The rekey job is a background sweep with no request behind it; a wrong or stale MODEL_PROVIDER_SECRET on one pod would otherwise retire every migrated row in a single pass. The row stays as it is and is retried next sweep; the request path decides on rows it actually needs (Session.advance).

## session.go

### `BeginRequest`

BeginRequest is what the request path knows before it contacts a provider.

### `BeginRequest.OrgID`

OrgID is the request's AUTHORITATIVE organization (from the gin context, never a header). Nil means the pool cannot apply.

### `BeginRequest.ProviderEndpoints`

ProviderEndpoints are EVERY URL the provider row could send the request to: the endpoints list AND base_url (the client falls back to base_url when the endpoint list is unhealthy). A pooled secret is released only when all of them are HTTPS hosts on the configured allowlist — "kind == anthropic" is a label an admin can put on any URL.

### `BeginRequest.AffinityKey`

AffinityKey is the request's credential-affinity key, sessionrouting.Keyer.Affinity: HMAC over the org, user, model and the request's routing session key. Zero (a caller with no request session, such as the Insights summarizer) keeps the per-(user, model) key.

### `Session`

Session is one request's walk through the credential order. A nil \*Session is valid everywhere and means "provider key, no pool involvement", so the handler never branches on whether the pool is on.

The sequence is a list of steps; a nil step is the provider key. pool_first is [pool…, provider]; provider_first is [provider, pool…]. Next advances on a credential rejection only — an outcome that produced no generation — so a retry can never bill one generation twice, and at most MaxRetries times per request so one request cannot walk an entire large pool.

### `Session.affinityKey`

affinityKey is where a success records the credential (AffinityStore).

### `Session.steps`

- `steps       []*Credential`: nil entry = provider key

### `Session.blockedFingerprints`

blockedFingerprints are accounts a real 429 has just quarantined; sibling credentials of that account in the (stale) candidate snapshot are skipped.

### `Session.prev`

prev is the state before the last Next, so a retry whose client could not even be built can be undone and attribution stays with the credential that was actually contacted.

### `Session.servedSource`

servedSource is what the response the client received was produced with.

### `Service.Begin`

Begin decides whether the pool applies to this request and, if so, builds the credential order. It never errors: any failure resolves to the provider key and is logged, because a pool outage must not become an inference outage.

- `if !IsClaudeModel(req.Shape.modelID()) {`: The pool's credentials are Anthropic subscription tokens. A provider row can carry other vendors' models too (the in-cluster CLI proxy exposes Gemini, GPT and DeepSeek under one anthropic-kind row), and a pooled token sent for one of those is routed to the Claude account upstream, where the model is unknown. Only Claude traffic may use it.
- `return nil`: This request would be shape-rejected on a pooled subscription token, and Tokevo does not rewrite bodies to fit one. Hand it to the provider key without burning a pooled call.
- `key := legacyAffinityKey(req.UserID, req.Shape.Model)`: Affinity: keep a session on the credential it last used so the account's prompt cache keeps hitting. Owner-hinted rows already lead the repository's order and win ties. Only the Selectable candidates above can be reordered: affinity never admits a credential (affinity.go).

### `Service.endpointsAllowed`

endpointsAllowed is the release gate for a pooled secret: every endpoint the provider row could route to must be HTTPS and on the allowlist. An empty endpoint list is refused — the token would go somewhere unknown.

### `HostAllowed`

HostAllowed reports whether rawURL is an HTTPS URL whose host is on the allowlist. Shared with the token validator, whose target is a URL too.

### `Session.advance`

advance moves to the next usable step, decrypting pool credentials lazily. It skips: siblings of an account a real 429 just quarantined, and rows that fail to decrypt — those are marked invalid, because a row under a key this process CAN open that still does not open is corrupt, and leaving it active would reselect it on every request. Returns false when the order is exhausted.

- `log.Warn().Int64("credential_id", step.ID).Str("key_id", step.KeyID).`: A key id this process has no key for is a ROTATION artefact, not a broken row: during a rolling deploy an older pod meets rows the newer pods' rekey job already rewrote. Skip it; never invalidate it.
- `log.Warn().Err(err).Int64("credential_id", step.ID).Str("key_id", step.KeyID).`: Under a key we DO hold, a failure is corruption (or a row moved between organizations): retire it so it is not reselected on every request.

### `Session.Credential`

Credential is the secret to put on the NEXT upstream call. nil means the provider's own key. Safe on a nil session.

### `Session.Observe`

Observe records what the upstream said about the credential in use and updates the affinity. It is called on every outcome, success or failure.

- `log.Warn().Int64("credential_id", id).Uint("org_id", s.orgID).Str("model", s.model).`: The account is fine; the request lacked the identity block. Detection should have caught this — count it loudly, touch nothing.
- `if s.poolStep.AccountFingerprint != "" {`: The repository quarantines every sibling of the account; mirror that in this session's snapshot so Next does not immediately retry one.

### `Session.Next`

Next is called after a credential rejection. It reports whether another credential (possibly the provider key, returned as nil) is available for a retry. It returns false when the rejection was not a credential fault, the per-request retry cap is reached, or the order is exhausted; the handler then surfaces the error as it always did. A Next that the caller could not act on (the replacement client failed to build) is reverted with Undo.

### `Session.Undo`

Undo reverts the last Next: the caller could not contact the next credential (its client failed to build), so the error the client sees, the header and the usage attribution must all name the credential that WAS contacted.

### `Session.Served`

Served reports the source and pool credential id of the response the client received. Safe on a nil session: provider key, no id.

### `ObservationFromResponse`

ObservationFromResponse builds an Observation from an upstream status, its headers (may be nil) and its body text.

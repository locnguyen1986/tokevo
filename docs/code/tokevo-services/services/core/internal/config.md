# tokevo-services/services/core/internal/config

## config.go

Load parses environment variables into Config and performs minimal validation.

### `pgIdentRE`

pgIdentRE matches an unquoted Postgres identifier (letter/underscore then letters/digits/underscores). Used to validate config-supplied schema names before they are interpolated into SQL or DSN options.

Mirrors tokevo/contract/dbutil.PgIdentRE; kept as a local copy because the config package is intentionally a low-level leaf and should not pull in the dbutil dependency just for one regex.

### `globalConfig`

Global singleton for backwards compatibility with envs package

### `BillingModeDisabled`

The process-wide billing activation modes this config accepts.

They are string constants here rather than the billingattempt.Mode type because config is intentionally a low-level leaf: importing a domain package for two string values would make every domain change a potential config change. The two are pinned together by a test in the billing wiring.

BillingModeDisabled is the default. Nothing is written, nothing is contacted, and the request path is unchanged.

### `BillingModeShadow`

BillingModeShadow observes and charges nothing (ADR-0002 AT-4: never debited, not even later). Billing IS consulted per org; its answer is capped at SHADOW.

### `BillingModeAuthority`

BillingModeAuthority uses billing's per-org activation answer verbatim, enforcing modes included. It is the setting under which money moves, and it is a separate value from the per-org state names on purpose: it says "this process will act on what billing decides", never "every org is enforced".

### `Config`

Config holds all environment backed configuration for tokevo-core.

BillingActivationEpoch is frozen onto every attempt (ADR-0002 AT-2) so an attempt admitted under a superseded epoch stays identifiable forever.

Billing C2: settlement, delivery and reconciliation

Billing C1: ceilings, caps and unit bounds

System Admin (comma-separated emails that get admin role)

### `Config.InferenceCooldownMax`

InferenceCooldownMax bounds how long ONE upstream 429 can park a provider. The cooldown is checked before every capacity limit, so while it holds, every caller of that provider is refused -- which makes a long upstream Retry-After an outage we inflict on ourselves long after the upstream recovered. It ships at 60 s: a few more upstream 429s while the provider recovers is cheaper than minutes of instant refusals for every caller. An operator can still raise it, up to trafficlimit.MaxCooldown (15 min).

### `Config.InferenceDialectRefusals`

InferenceDialectRefusals lists the frozen inference routes whose admission refusals (credit gate, usage limit, traffic-guard) are written in the route's own error dialect instead of the flat AZ-30 envelope (B3): "messages" answers Anthropic's {"type":"error","error":{...}}, "chat" and "responses" answer OpenAI's {"error":{...}}; "all" is all three. Status, Retry-After and the `billing` / `result` siblings are unchanged. Empty (the default) keeps the flat envelope on every route, byte for byte.

### `Config.UnknownModelRejectTTL`

UnknownModelRejectTTL is how long the model gate keeps the 404 it recorded for an (organization, route, model) that nothing can serve, so a repeat is answered before the body is validated or parsed and before the user load (handlers/inference/modelgate). Every replay still re-checks the catalog resolution and the organization's own keys, so a model that becomes servable stops being refused as soon as the resolution cache sees it. 0 turns the replay off; the answer is then the handler's on every request, as before.

### `Config.DBPostgresqlWriteDSN`

Database - Read/Write Split (required, no defaults)

### `Config.DBSchema`

DBSchema is the Postgres schema that holds every table this service reads or writes. Threaded into GORM (via search_path on each connection) and into the migration runner. Renaming is supported but requires moving existing data (see docs/reference/db-schema-rename.md).

### `Config.JWTSigningSecret`

Scoped signing material for audited operator impersonation. Inbound authentication continues to require gateway delegation verification.

### `Config.OAuthRedirectURIsExtra`

OAuthRedirectURIsExtra lists ADDITIONAL callback URIs the token proxy will redeem a code against, beyond OAuthRedirectURI. One deployment serves several frontends from different origins (the customer app and the admin console), each with its own callback, and the token exchange's redirect_uri must byte-match the one the authorize request used — so a single value cannot serve both.

This is an allowlist, not a passthrough: /v1/auth/oidc/token accepts a caller-supplied redirect_uri only when it exactly matches an entry here (or OAuthRedirectURI), so a caller still cannot invent a redirect target. Keycloak's own Valid Redirect URIs remain the outer boundary; this list must be a subset of what is registered there.

### `Config.InsightsSummaryBaseURL`

Insights prompt summaries. Summaries run on the internal model a platform administrator chose per organization in the console (organizations.internal_model), through core's own catalog → provider routing on the provider's stored credential; none of these fields is required for that. MODEL alone is the deployment-wide default for organizations without a chosen model, and BASE_URL + API_KEY + MODEL together (the legacy shape) point those organizations at an external OpenAI-compatible endpoint instead. An organization with no model anywhere answers 503 summaries_unavailable and is not summarised.

### `Config.NotificationSMTPHost`

Notification email (budget threshold alerts today). With no host the alerts are still recorded and their deliveries logged as skipped. Credentials require TLS; STARTTLS is required unless NOTIFICATION_SMTP_REQUIRE_TLS is false (a local mail catcher).

### `Config.NotificationAppURL`

NotificationAppURL is the customer app's public URL, for links in alerts.

### `Config.NotificationDispatchInterval`

NotificationDispatchInterval is how often the outbox is drained.

### `Config.InsightsLinkInterval`

Insights ↔ usage reconciler: joins metered requests to client sessions by request id, session id, launch id or time window, and builds request-derived sessions where no telemetry arrived. Always on; with no Insights organization a tick is one cheap query. The lookback bounds re-evaluation of weak links; the gap is the silence that ends a request-derived session.

### `Config.BillingURL`

Billing (billing plan C0). Every field defaults to the inert configuration: BillingMode DISABLED means the admission coordinator writes no attempt row and contacts no peer, so an undeployed billing service cannot affect the request path.

There is deliberately NO envDefault for BillingURL or the service token. A default URL would make a missing configuration look like a working one, and the failure mode of that mistake is either free inference for an enforced org or a 503 on every request.

### `Config.BillingOpsToken`

BillingOpsToken is core's credential for billing's OPERATOR surface, /internal/v1/ops/\*, relayed under /v1/admin/billing/ops for the admin console. It is a separate secret from BillingServiceToken on purpose: billing keys one credential per caller so a leak names its path, and this one grants refunds, activation changes and freeze overrides. Unset leaves the admin routes mounted and answering 503 with the knob's name.

### `Config.BillingMode`

BillingMode is the process-wide CEILING on what billing's per-org answer may mean in this deployment. Three values, validated in Load:

```text
DISABLED   billing is not consulted at all; every subject resolves DISABLED,
           no attempt row is written and no peer is contacted. The default,
           and what keeps an existing deployment byte-identical to its
           pre-billing behaviour.
SHADOW     billing IS consulted per subject and the answer is capped at
           SHADOW: an org billing reports as ENFORCED is observed, never
           charged. This is the soak gate as a configuration.
AUTHORITY  billing's per-org answer is used verbatim, enforcing modes
           included. This is the setting under which money moves.
```

The per-org state names (ENFORCING / ENFORCED / PAUSED_CLOSED) remain REFUSED here, and that has not changed: they are per-organization states reached through the two-phase cutover, and a process-wide ENFORCED would enrol every org at once — including ones with no wallet, which is exactly what the staged-enrolment runbook exists to prevent. AUTHORITY is how a deployment opts in to acting on those states without asserting them.

### `Config.BillingUIDisabled`

BillingUIDisabled tells the apps that this deployment runs no billing service (the Lite default), through GET /v1/auth-config's billing_enabled. It is presentation only: the gateway mounts /v1/billing/\* from TOKEVO_BILLING_URL alone, and usage is metered either way.

### `Config.BillingJobsEnabled`

BillingJobsEnabled is the default-off switch for the billing background machinery: the admission reaper, the lifecycle-outbox dispatcher, AND the org-lifecycle emission that feeds that outbox.

It exists because "inert" and "not running" are not the same thing. With BillingMode=DISABLED the coordinator writes no attempt rows, so the reaper finds nothing — but it still issues four queries per tick, in every deployment, forever, against tables that are empty by construction. That is load and log noise with no possible finding.

IT GOVERNS NEW PRODUCTION ONLY. Both loops honour it when there is nothing outstanding, and override it when there is: they keep watching for durable work and start if any appears, because disabling production must never mean abandoning work already recorded.

So the accurate statement is "no new facts are produced, and the loops poll on a five-minute safety tick instead of their working interval" — NOT "the loops never run" and NOT "nothing queries the database".

Gating only the dispatcher would leave organization writes appending lifecycle facts that nothing delivers: an unbounded backlog in every deployment with no billing service, and a first drain that replays the whole history of org changes on activation day. So emission is gated too.

KNOWN GAP, AND A C1 ACTIVATION PREREQUISITE: organizations created, deleted or changed while emission is off leave no durable fact behind, so turning the flag back on resumes FUTURE events and cannot reconstruct the missed ones. Before C1 can trust billing-side lifecycle state, activation must perform a current-state snapshot/backfill or fail closed. Re-enabling emit+drain is not by itself sufficient.

It is a SEPARATE knob from BillingMode rather than derived from it, and that is the point: the wiring has to be rehearsable before activation day. Setting this true with BillingMode=DISABLED runs the reaper against an empty attempts table and exercises the emit→drain round trip for real — the smoke test that proves the jobs are constructed, scheduled and hitting the right schema. It needs a reachable billing peer to be a clean rehearsal; without one the dispatcher will retry and log, which is a configuration error worth seeing in staging rather than on cutover.

Any non-DISABLED mode forces it on: once attempt rows exist, an unswept DISPATCHING row from a CREDIT_AUTHORIZED admission is a stranded credit hold, so this must not be able to express "billing on, reaper off".

### `Config.BillingMaxRequestDuration`

BillingMaxRequestDuration and BillingClockSkewAllowance derive stale_after (ADR-0002 AT-9), which MUST NOT be shorter than the enforced maximum request duration plus a skew allowance: a short sweep timer turns slow generations into UNCERTAIN rows and floods the operator queue.

### `Config.BillingEvidenceWindow`

BillingEvidenceWindow bounds the AT-34 single-resolution window.

### `Config.OrgProvisioningEnabled`

OrgProvisioningEnabled gates the personal-org provisioning driver — the core-side loop that creates a personal org for a zero-org user's first API key and drives auth's provisioning intent to ACTIVE (ee/docs/billing-subject-contract.md §2).

Default FALSE, matching the same-named flag on the auth side. It stays false until BOTH halves are deployed: the driver calls auth's /api/auth/internal/org-provisioning-intents endpoints, which do not exist until the A2b work merges.

### `Config.OrgProvisioningInterval`

OrgProvisioningInterval is the driver's poll period. The intents gate a credential a user is waiting on, inside PP-5's 15-minute deadline.

### `Config.OrgProvisioningBatchSize`

OrgProvisioningBatchSize caps how many intents one cycle examines per state.

### `Config.OrgDomainDNSServer`

OrgDomainDNSServer sends organization-domain verification lookups to one DNS server (host:port) instead of the system resolver — for split-horizon networks and local stacks that serve test zones. Empty uses the system resolver.

### `Config.OrgDomainRecheckInterval`

OrgDomainRecheckInterval is how often a DNS-verified organization domain is looked up again. 0 turns the re-check job off.

### `Config.OrgDomainRecheckGrace`

OrgDomainRecheckGrace is how long a verified domain's TXT record may stay missing before the domain returns to pending and stops auto-join.

### `Config.OrgDomainRecheckBatchSize`

OrgDomainRecheckBatchSize caps the domains one re-check pass looks up.

### `Config.BillingSettlePersistTimeout`

BillingSettlePersistTimeout bounds the SYNCHRONOUS settlement tail.

AT-16 removes the fire-and-forget usage write, so settlement is now on the response path for a non-streaming call — which ADR-0002's Consequences names as the cost of AT-16. This is what keeps that cost stated rather than open-ended, and the default matches the timeout the Responses producer already applied to its own synchronous recording, so making the other four synchronous does not make any of them unbounded.

### `Config.BillingChargeDispatchInterval`

BillingChargeDispatchInterval bounds how long a committed resolution can be unknown to billing — which is a bound on how long a customer's hold stands after their request finished. It is the shortest of the three settlement loops for that reason.

### `Config.BillingChargeClaimLease`

BillingChargeClaimLease is how long a dispatch claim is exclusive. It MUST comfortably exceed BillingHTTPTimeout, or a worker's claim expires while its resolve call is still in flight and a second worker sends the same envelope — harmless for correctness (billing is idempotent on charge_event_id) and pure waste.

### `Config.BillingChargeBackoffBase`

BillingChargeBackoffBase and BillingChargeBackoffMax are the delivery retry schedule, doubled from the base to the cap. Deterministic, because it is stored on the row: a random delay would write a next_attempt_at another worker cannot reason about.

### `Config.BillingChargeMaxAttempts`

BillingChargeMaxAttempts bounds the retry schedule before an envelope is dead-lettered. Zero would disable the DLQ, which is NOT the safe default: a resolution that can never be delivered would then retry forever behind a lag metric, which is the "alert nobody looks at" failure in slow motion.

### `Config.BillingFinalizerInterval`

BillingFinalizerInterval bounds how long an abandoned attempt holds a customer's credit past the reaper's strand, and how soon after the AT-34 window closes the AT-36 audited release happens.

### `Config.BillingFinalizerLease`

BillingFinalizerLease is how long a fence claim is exclusive. It MUST exceed the provider query's own timeout, or the claim expires mid-query, a second finalizer raises the token, and the first one's settle matches zero rows — its whole pass wasted.

### `Config.BillingReconcileEnabled`

BillingReconcileEnabled gates the row-level reconciliation.

It is the only one of the three settlement loops behind a flag, because it is the only one that writes nothing but its own cursor: a deployment can leave it off without changing any money behaviour, and turning it on is the cheapest way to find out whether the other two are correct. The other two are not optional in the same sense — without the dispatcher settlements never reach billing, and without the finalizer abandoned holds never release.

### `Config.BillingCeilingInputSafetyBasisPoints`

BillingCeilingInputSafetyBasisPoints inflates the prompt-token estimate before it is priced into the ceiling. 2500 = +25%.

It exists because the prompt figure is a heuristic and the two error directions cost different things: an under-estimate makes rated_actual exceed authorized_amount, which AZ-29 answers by tripping the circuit breaker and failing every subsequent ENFORCED admission on the route until a human reviews it. The margin turns a near-certain breaker trip into a rare one, at the price of reserving credit the request cannot consume. It is always bounded by the model's declared context length, so it can never inflate past what the provider could physically accept.

### `Config.BillingCeilingOpaqueInputEnvelopeTokens`

BillingCeilingOpaqueInputEnvelopeTokens budgets provider-added framing. Zero uses the domain default; negative values are rejected at startup.

### `Config.BillingMaxInFlightPerSubject`

BillingMaxInFlightPerSubject caps how many un-settled credit authorizations one billing subject may hold at once. 0 disables the cap.

The design requires aggregate loss to be capped per route and per org. This is the count half: a subject with a thousand simultaneous holds has a thousand ceilings of the platform's risk outstanding, and any systematic mispricing is multiplied by that number before the breaker notices.

### `Config.BillingMaxExposurePerSubject`

BillingMaxExposurePerSubject caps the SUM of authorized_amount over one subject's un-settled attempts, as a decimal USD string. Empty or "0" disables the cap.

The amount half of the same bound: many cheap requests and one enormous one are both ways to hold more of the platform's exposure than an operator intended, and only two numbers can express both.

It is a STRING rather than a float because it is money: a float64 env value would introduce a rounding error into a figure compared against numeric(24,12) sums.

### `Config.BillingMaxImagesPerRequest`

BillingMaxImagesPerRequest bounds the `n` an image request may ask for.

An unbounded count is an unbounded cost, which AZ-27 refuses rather than authorizes. The Images API is forwarded byte-for-byte, so a count over the cap cannot be clamped: it makes the request unboundable, which a charged organization sees as 422 (handlers/inference/image).

### `Config.RealtimeEnabled`

Realtime (handlers/inference/realtime): the OpenAI Realtime surface over WebSocket and WebRTC. RealtimeEnabled is the feature switch; with it off the routes answer 404. A session (WebSocket or WebRTC call) is closed after RealtimeMaxSessionSeconds, and a WebSocket session with no frame in either direction for RealtimeIdleTimeoutSeconds. Every turn is capped at RealtimeMaxOutputTokens output tokens, which is the bound its credit hold is priced at. RealtimeMaxSessionsPerOrg caps one organization's (or, without one, one user's) open WebRTC calls across replicas and its WebSocket sessions on each replica; 0 is no cap.

### `Config.RealtimeTranscriptionModel`

RealtimeTranscriptionModel is the catalog model a transcription-only session (?intent=transcription) is probed on and whose provider it dials before its client names one; empty tries the built-in list.

### `Config.SpeechEnabled`

Speech (POST /v1/audio/speech, handlers/inference/realtime/speech.go): text read aloud by a Realtime model. SpeechModel serves a request that names an OpenAI TTS model (tts-1, gpt-4o-mini-tts) or none; SpeechFallbackModel, when set, gets a sentence the default model would not read back verbatim. SpeechRetries bounds the attempts per sentence after the first; SpeechMaxInputChars the input length (OpenAI's limit is 4096). All are read per request (config.Runtime), so they apply without a restart.

### `Config.BillingMaxWebSearchesPerRequest`

BillingMaxWebSearchesPerRequest bounds the per_web_search unit when a request enables server-side web search without declaring its own max_uses.

A model with no per_web_search price line is unaffected by this value; it is consulted only when the catalog actually charges for the unit, and it is an UPPER BOUND rather than an expectation.

It is ALSO the hard limit the search-execution loop enforces. Pricing a bound the tool loop could exceed would not be a bound at all: the ceiling would be computed for five searches and the model could run twenty.

### `Config.BillingMaxChoicesPerRequest`

BillingMaxChoicesPerRequest caps the OpenAI `n`.

`n` MULTIPLIES the billable output: one request, n independently generated completions, each up to max_tokens, all billed. An unbounded count is an unbounded cost, which AZ-27 refuses rather than authorizes — so the gate clamps to this value rather than rejecting, because the fix is one integer and serving the capped number is a result the caller can act on.

0 disables the cap, which is safe only because the ceiling prices whatever count it is given: the bound remains a bound, it is just a larger one.

### `Config.KeycloakEnabled`

Keycloak OIDC Auth (external identity provider)

### `Config.KeycloakPublicURL`

KeycloakPublicURL is the address BROWSERS use to reach the identity provider, when it differs from the one this service uses (a private in-cluster name, or a container hostname in local compose). It is what /v1/auth-config advertises as auth_url; every server-side call keeps using KeycloakBaseURL. Empty means "the same as the base URL".

### `Config.APIKeyPrefix`

APIKeyPrefix is how this deployment's own keys start, so guardrails can recognise one in a prompt.

### `Config.ModelProviderSecret`

ModelProviderSecret (default DefaultModelProviderSecret) also keys the routing-only session hashes (domain/routing/sessionrouting derives its own key from it), so no second secret has to be shared across replicas.

### `Config.BYOKAllowEndpointOverride`

Bring your own key (domain/routing/orgcredential) Organization provider keys are encrypted with the Claude Pool cipher key above (TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY, AAD bound to the org and row); without it keys cannot be stored and BYOK answers 503 on writes. BYOKAllowEndpointOverride lets BYOKEndpointOverrides ("anthropic=http://byokstub:9877/v1,openai=…") replace the templates' official HTTPS endpoints — for local and CI runs against a stub only. A production deployment leaves it off, so a customer key only ever goes to the provider's own API.

### `Config.ClaudePoolEnabled`

Claude Pool (domain/routing/claudepool) ClaudePoolEnabled is the platform switch. Off (the default) means the pool does not exist: the selector is never consulted, the admin API answers 404.

### `Config.ClaudePoolTokenEncryptionKey`

ClaudePoolTokenEncryptionKey encrypts pooled secrets at rest (AES-256-GCM, HKDF-derived per key id). Required when the pool is enabled; core refuses to boot otherwise, the same posture as TOKEVO_BILLING_URL.

### `Config.ClaudePoolUtilizationCeiling`

ClaudePoolUtilizationCeiling skips a credential whose last observed five-hour utilization (Anthropic's own header) is at or above this fraction.

### `Config.ClaudePoolAffinityTTL`

ClaudePoolAffinityTTL keeps one (user, model) pair on one credential so the account's prompt cache keeps hitting.

### `Config.ClaudePoolValidationBaseURL`

ClaudePoolValidationBaseURL is where a newly registered token is proven live with one count_tokens call.

### `Config.ClaudePoolAllowedHosts`

ClaudePoolAllowedHosts are the only hosts a pooled secret may be sent to (HTTPS only). A provider of kind anthropic pointed anywhere else gets the provider key, never a pooled token.

### `Config.ClaudePoolMaxRetries`

ClaudePoolMaxRetries caps per-request fall-through after a credential rejection.

### `Config.providerEntry`

Cached bootstrap entry built from env vars (not parsed from env directly)

### `Config.ReferencePricesURL`

ReferencePricesURL is a public price list in OpenRouter's /models format. Previewing a first-party provider that lists no prices suggests this list's price for each model it names exactly; an administrator confirms before anything is saved. "off" makes no request. Requests carry no key and no customer data.

### `Config.CatalogSyncMode`

CatalogSyncMode is what a provider sync writes. "legacy" (the default) creates models and offerings as before; "inbox" only records what the provider listed in the Discovery inbox, links rows to existing offerings, adds synced costs, and pauses or resumes offerings the provider stops or resumes listing. Read once at startup.

### `Config.PriceSource`

PriceSource is where inference reads a price from. "legacy" (the default) reads provider_models.pricing as before; "shadow" also resolves the offering price versions and counts every difference without using them; "offerings" routes by the admins' offering order, holds the highest sell price over the offerings the router may pick, charges the serving offering's sell price and records its cost version, and boot refuses it while a routable offering lacks a sell or cost version or CATALOG_SYNC_MODE is not inbox. Read once at startup.

### `Config.CORSExtraOrigins`

- `` CORSExtraOrigins string `env:"CORS_EXTRA_ORIGINS"` ``: Comma-separated additional allowed origins

### `Config.MediaStorageBackend`

Media Storage (formerly media-api service)

### `Config.ResponseRouteRetentionDays`

ResponseRouteRetentionDays bounds response_routes (which provider minted a Responses-API id). Providers keep stored responses ~30 days, so older routes are dead weight.

### `Config.MediaPublicURL`

- `` MediaPublicURL             string `env:"MEDIA_PUBLIC_URL" envDefault:"http://localhost:8080"` ``: Public URL for media access

### `Config.StreamTimeout`

StreamTimeout is the ceiling on one upstream exchange, streaming or not: headers, body and the drain after a client hangs up. It is a backstop for a runaway response, not the limit a working stream should meet. At 600s it truncated agent turns that were still producing tokens, so it now sits an hour out and StreamIdleTimeout catches an upstream that has stopped.

### `Config.StreamIdleTimeout`

StreamIdleTimeout ends an upstream exchange once this long passes with nothing from the upstream: no response headers, then no body byte. A non-streaming answer sends no header until it is done, so it is bounded by this too. 0 turns the check off. It is read per forward.

### `Config.StreamKeepAliveInterval`

StreamKeepAliveInterval is how long an SSE response to the client may sit silent before core writes a `: keep-alive` comment, so edge proxies that time out an idle connection (NGINX's 60s, Cloudflare's 100s) keep it open while a model reasons. 0 turns keep-alives off. It is read per forward.

### `Config.StreamEarlyCommitAfter`

StreamEarlyCommitAfter is how long a streaming request on chat, messages or responses waits for the upstream's response headers before core starts the stream itself (a 200 plus keep-alives), so an upstream that sends nothing until its first token is not cut by the edge. An upstream that answers first is relayed unchanged. 0 turns it off, and so does STREAM_KEEPALIVE_INTERVAL=0: a started stream relies on keep-alives to stay open. It is read per forward.

### `Config.InternalEmailDomains`

Internal Access Control Comma-separated list of email domains allowed to access internal features (e.g., usage dashboard)

### `Config.RedisURL`

Shared Redis client. Used as the default backend for any cache whose own \*_REDIS_URL is unset. Mirrors the platform/api-gateway REDIS_\* env contract: REDIS_URL is a comma-separated host:port list (NOT a redis:// URL — legacy per-cache \*_REDIS_URL still parses with redis.ParseURL). REDIS_MODE picks the topology.

### `Config.ArchiveS3Bucket`

The platform bucket of data capture. The names are those of the request archives it replaced.

### `Config.CaptureEnabled`

Data capture (docs/reference/data-capture.md). The pipeline only does work for organizations whose data_capture feature is on; CAPTURE_ENABLED is the deployment kill switch. The platform bucket reuses ARCHIVE_S3_\* under its own key prefix. CAPTURE_DB_DSN points the outbox at a separate Postgres (same migrations) when capture volume should not share the core instance; empty means a dedicated small pool on the core DSN.

### `Config.CaptureLocalStoragePath`

CAPTURE_LOCAL_STORAGE_PATH is a directory for capture bodies and blocks on a single-host (Lite) deployment with no object storage. It is the platform store only when no ARCHIVE_S3_\* platform bucket is configured (the bucket wins when both are set); keys keep the CAPTURE_S3_KEY_PREFIX layout. Several core replicas must not use it: each sees only its own disk. Local files have no presigned URLs: core serves raw-record and export downloads through its own authenticated routes instead.

### `Config.GuardrailsCloakSecret`

TOKEVO_GUARDRAILS_CLOAK_SECRET derives every organization's guardrail cloak key (domain/content/guardrail): stand-ins are HMAC(secret, org, version). Empty disables cloak — rules that ask for it mask instead. Changing it changes every stand-in (one prompt-cache miss per conversation).

### `Config.CaptureDestinationAllowPrivateEndpoints`

CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS admits http and loopback / private organization bucket endpoints (a local MinIO such as http://capture-minio:9000); link-local (cloud metadata) addresses stay refused at save and at dial. Local development only: off, an organization endpoint must be https on a public host.

### `Config.UsageWriterBuffer`

Usage batch writer (analytics A4): usage events queue in a bounded buffer and flush as one multi-row insert per batch-size/interval, replacing per-request inserts + per-row rollup triggers.

### `Config.UsageJournalMode`

USAGE_JOURNAL_MODE selects where durable usage intake lives: "db" (the shared usage_journal_entries table every replica drains, migration the schema; the file journal under USAGE_JOURNAL_DIR is only its outage fallback) or "file" (the per-replica file journal alone, which needs persistent storage per replica). Anything else fails boot.

### `Config.UsageRetentionDays`

UsageRetentionDays is not applied: token_usage rows are kept forever, because usage reports and settlement checks read the raw rows. A value above 0 only makes the partition job log usage_retention_blocked.

### `Config.LoginMethods`

LoginMethods lists the identity-provider buttons /v1/auth-config advertises, in order: "google" and "microsoft", whose Keycloak identity provider alias matches the name. "none" alone means no provider buttons. The default keeps the historical Google-only page.

It decides only what the page DRAWS: the providers themselves are enabled in the Keycloak realm. The Tokevo-served methods (email and password, emailed code) and self sign-up are not listed here; the auth service owns them and the sign-in pages read them from it.

Hot: /v1/auth-config reads the runtime snapshot per request.

### `Shared`

Shared returns the process-wide Config instance, loading it on the first call. Boot code and DI providers must use this instead of Load so the whole process reads ONE instance: admin overrides (adminconfig.ApplyOverrides) and hot-reloads mutate the shared instance, and they are silently lost by any code path holding a privately Loaded copy. Load stays exported for tests that need a fresh parse.

### `Config.GetDatabaseWriteDSN`

GetDatabaseWriteDSN returns the write database connection string.

### `Config.GetDatabaseReadDSN`

GetDatabaseReadDSN returns the read database connection string. If DB_POSTGRESQL_READ1_DSN is set, it returns that. Otherwise, falls back to write DSN (no replica configured).

### `GetGlobal`

GetGlobal returns the global config instance for backwards compatibility. Deprecated: Use dependency injection with Load() instead.

### `GetEnvReloadedAt`

GetEnvReloadedAt returns when the environment was last reloaded Deprecated: Use GetGlobal().EnvReloadedAt instead

### `Config.ProviderBootstrapEntries`

ProviderBootstrapEntries returns the configured provider definitions.

### `Config.IsMediaLocalStorage`

IsMediaLocalStorage returns true if local storage backend is configured.

### `Config.BillingMaxExposurePerSubjectDecimal`

BillingMaxExposurePerSubjectDecimal parses the configured per-subject exposure cap.

It returns ZERO — which the coordinator reads as "no cap" — for an empty or unparseable value, and that is safe here only because Load already refused an unparseable one at boot. The parse is repeated rather than cached on the struct because config is a plain env-decoded value type and a derived field would have to be kept in sync with every hot-reload of the shared instance.

### `DefaultModelProviderSecret`

DefaultModelProviderSecret is MODEL_PROVIDER_SECRET's envDefault, named so boot can warn when a deployment still runs on it. A test pins the two.

## cli_command.go

`ParseCLICommand` checks the name people type in place of `tokevo` (`CLI_COMMAND`), at start, in the console and when an override is applied. Empty means `tokevo`. `takenCommands` matches `TAKEN` in the CLI's `commands/alias.rs`.

## dialect_refusals.go

### `DialectRefusalRouteNames`

DialectRefusalRouteNames are the values INFERENCE_DIALECT_REFUSALS accepts. handlers/inference/refusaldialect maps them onto routes; they are listed here because config is a leaf and refuses a typo at boot rather than silently leaving a route on the flat envelope.

## fixed.go

### `fixed`

fixed holds the values that are the same in every deployment: batch sizes, intervals, leases and timeouts inside core. They are fields rather than constants so a test can use its own. A value that a deployment needs to change becomes an env-tagged field of Config.

## load.go

### `Load`

- `const maxMediaRetentionDays = int((1<<63 - 1) / (24 * time.Hour))`: Retention is enforced on reads; reject immediate expiry and duration overflow.
- `if cfg.ClaudePoolEnabled {`: The Claude Pool stores third-party secrets; enabling it without a key would fall back to nothing, so refuse to boot rather than guess.
- `if cfg.JWTSigningSecret == "" {`: Dormant legacy constructors receive an ephemeral key when impersonation is disabled. Enabling impersonation requires explicit stable material.
- `cfg.BillingURL = strings.TrimRight(strings.TrimSpace(cfg.BillingURL), "/")`: Billing (PR C0)

  The default is DISABLED everywhere, and that is the whole safety story of this PR: with mode DISABLED the admission coordinator writes no attempt row, contacts no peer, and the request path behaves exactly as it did before billing existed.
- `case "ENFORCING", "ENFORCED", "PAUSED_CLOSED":`: These three are CEILINGS on what billing's per-org answer may mean here, not assertions about any org's state.
- `return nil, fmt.Errorf(`: Refused at boot rather than discovered from traffic. SHADOW without a reachable peer writes attempt rows that nothing will ever settle, and the operator would find that out from a growing table.
- `cfg.BillingJobsEnabled = true`: Forced, not merely defaulted. An enabled billing mode with the sweeper switched off would leave every crashed DISPATCHING attempt holding a credit authorization that nothing releases — the operator's symptom is customers who cannot spend credit they have not used.
- `if cfg.BillingEvidenceWindow <= cfg.BillingMaxRequestDuration+cfg.BillingClockSkewAllowance {`: AT-9: stale_after is derived from the enforced maximum request duration PLUS a clock-skew allowance and MUST NOT be shorter. The evidence window (AT-34) has to outlast that, or an attempt could pass its single-resolution deadline before it is even eligible to be swept — and AT-36 would then release a hold the finalizer never had a chance to resolve.
- `cfg.BillingMaxImagesPerRequest = 10`: An unbounded image count is an unbounded cost, which AZ-27 refuses rather than authorizes — so 0 cannot mean "no cap" here the way it does for the exposure bounds.
- `if cfg.RealtimeMaxSessionSeconds <= 0 {`: The realtime bounds price every turn's hold, so none of them may be unbounded: a non-positive value takes the default.
- `if cfg.RealtimeMaxSessionsPerOrg < 0 {`: 0 is the deliberate "no cap"; a negative value is a mistake and must not lift the limit, so it takes the default.
- `globalConfig = cfg`: Update global singletons for backwards compatibility

### `knownLoginMethods`

knownLoginMethods are the identity-provider buttons the clients can draw.

### `LoginMethodsNone`

LoginMethodsNone is the explicit "no provider buttons" value.

### `normalizeLoginMethods`

normalizeLoginMethods lower-cases, de-duplicates and checks LOGIN_METHODS, keeping the configured order. An unknown name fails boot: a typo would otherwise silently drop a button from the sign-in page. An empty list means the historical default, Google; "none" (alone) is how to ask for no buttons.

### `ParseLoginMethods`

ParseLoginMethods validates a comma-separated LOGIN_METHODS value with the same rules boot applies, so the console cannot store what boot would refuse.

## provider_configs.go

### `ProviderBootstrapEntry`

ProviderBootstrapEntry describes a provider that should be bootstrapped on startup.

### `ProviderBootstrapEntry.Category`

- `Category            string`: "llm" or "image"; defaults to "llm"

### `EndpointConfig`

EndpointConfig describes a single endpoint for a provider.

### `Config.remoteProviderEntry`

remoteProviderEntry is the provider REMOTE_LLM_ENABLED, REMOTE_LLM_PROVIDER_URL and REMOTE_API_KEY describe. Nil unless it is enabled and has a usable URL.

## runtime.go

This file implements the runtime configuration snapshot used by hot-reloadable admin settings (domain/platform/adminconfig).

The shared boot Config (Shared / GetGlobal) is mutated in place exactly once, before wiring, by adminconfig.ApplyOverrides. It is NOT safe to mutate after goroutines have started reading it. Online reload therefore never touches the boot instance: it clones the pristine baseline, applies the current overrides to the clone, and publishes the clone through an atomic pointer swap — the same pattern bootstrap/httpserver uses for its handler hot-swap. Call sites that want live values read Runtime() per use instead of holding a \*Config.

### `Config.Clone`

Clone returns a deep copy of c. Config is almost entirely value fields; the reference-typed members are copied explicitly so a published snapshot never aliases the boot instance. TestCloneCoversReferenceFields fails the build of this package's tests if a new reference-typed field is added without extending this method.

### `CapturePristine`

CapturePristine stores a clone of cfg as the pristine baseline — the env-parsed state BEFORE any admin override is applied. Reload rebuilds start from this baseline; without it, clearing an override could never restore the environment value once the boot instance had been mutated.

### `Pristine`

Pristine returns a fresh clone of the pristine baseline. Before CapturePristine has run (tests, partial boots) it falls back to cloning the boot config so callers always receive a private, mutable instance.

### `PublishRuntime`

PublishRuntime atomically replaces the runtime snapshot. The published Config must never be mutated afterwards — build a fresh clone per rebuild.

### `Runtime`

Runtime returns the current runtime configuration snapshot. Hot-reloadable settings must be read through this accessor per use, never captured at construction time. Before the first publish it falls back to the boot config, so behavior without the admin-settings subsystem is unchanged.

## stream.go

### `MinStreamKeepAliveInterval`

Bounds on the three live stream settings (keep-alive interval, idle timeout, early-commit window). All apply on the next forward, so a mistyped value takes effect at once: a 1ms keep-alive interval would make every silent stream write comments in a tight loop, a 1s idle timeout would cut nearly every non-streaming answer, and a 1s early-commit window would take the real status away from ordinary errors. Platform settings refuses values outside them, and the inference provider clamps whatever reaches it from the environment to the same numbers. Zero is always allowed: it turns the setting off.

### `MinStreamEarlyCommitAfter`

The early-commit window has to end before the shortest idle timeout in front of core, or the edge cuts the connection first. The ceiling is Cloudflare's 100s, the one no deployment behind Cloudflare can raise; a deployment behind a default NGINX (60s idle) needs the window under 60s, which the 30s default is. The floor keeps it well above a normal first token (p99 on the order of ten seconds), so fast answers keep their real status.

### `ClampStreamSetting`

ClampStreamSetting returns d brought inside [lo, hi]; zero or less is off and stays zero.

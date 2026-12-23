# Native Claude models through Pool

Ordinary `tokevo launch claude` leaves model selection, context size and
compaction to Claude Code. Tokevo resets a saved model for that session using
`--model default`; an explicit Claude argument after `--` wins. Explicit Tokevo
catalog launches retain their configured models and context overrides.

The server must still resolve and price the model Claude chooses. An Anthropic
provider can opt into native discovery without copying a pooled secret to a
client. This uses the existing provider administration and inference routes;
there is no new credential-distribution or billing-bypass API.

## Enable discovery

Use a platform administrator's existing provider API access. The provider must
be active, have kind `anthropic`, and point only at HTTPS endpoints allowed by
`TOKEVO_CLAUDE_POOL_ALLOWED_HOSTS`. The Pool must be enabled both platform-wide
and for the discovery organization, with an active shared credential.

1. Publish an operator-approved price document at a credential-free HTTPS URL.
   Start from [the versioned price snapshot](../../config/claude-native-prices.json).
   Check its rates against
   [Anthropic pricing](https://platform.claude.com/docs/en/about-claude/pricing)
   and its model IDs and limits against the
   [model reference](https://platform.claude.com/docs/en/models/overview)
   before you use it: these become the prices Tokevo charges. The feed does not
   cover every upstream feature or tier surcharge.
2. Read `GET /v1/admin/providers/{providerPublicId}` and retain its existing
   metadata. Add the following metadata entry through
   `PATCH /v1/admin/providers/{providerPublicId}`:

   ```json
   {
     "metadata": {
       "claude_native_models": "{\"organization_id\":123,\"pricing_url\":\"https://pricing.example.com/claude-native-prices.json\"}"
     }
   }
   ```

   Replace the example organization and URL. Merge with the provider's existing
   metadata rather than deleting its other entries. The discovery organization
   supplies a shared credential for metadata verification only; inference
   continues to select credentials using the authenticated caller's organization.
3. Preview with `POST /v1/admin/providers/{providerPublicId}/models/preview`.
   Confirm model IDs, limits and all four token prices.
4. Apply `POST /v1/admin/providers/{providerPublicId}/sync` with
   `{"auto_enable_new_models":true}`. Explicit native opt-in also enables
   startup/periodic reconciliation, independently of `MODEL_SYNC_ENABLED`.
   The interval is `MODEL_SYNC_INTERVAL_MINUTES`.
5. Verify `GET /v1/models`, then a real Claude launch. Do not force a Haiku
   default to make the smoke test pass.

Opting in authorizes synchronization and activation of newly verified routes,
including on an unknown-model request. A preview after opt-in is not a separate
activation approval barrier. For pre-activation review, review the published
price document and configuration before setting the metadata entry.

## Discovery and failure behavior

The server reads Anthropic's paginated Models API using a server-held shared
Pool credential. Private member credentials are excluded. Undated aliases are
verified using Anthropic's model lookup, while retaining the original alias in
inference requests. For subscription credentials that cannot use the Models API
(403/404), the server verifies the configured price-feed IDs using non-generation
`count_tokens` probes. These internal probes never change a user's request.

Only the intersection of verified model IDs, complete exact-decimal pricing and
verified token limits can become a route. A price document has a `version` and
`models` array. Each entry supplies an exact `id` and decimal strings for
`input_usd_per_million`, `output_usd_per_million`,
`cache_read_usd_per_million` and `cache_write_usd_per_million`.
Missing prices never mean free. `context_length` and `max_completion_tokens`
provide reviewed fallback limits when discovery does not return positive limits.
No client model or context setting is generated from this document.

Prices must be exactly representable by the existing micro-USD-per-1K catalog.
Malformed/duplicate prices, failed pagination, redirects and network failures
fail discovery without deleting existing routes. Existing model prices refresh
through the normal catalog; disabled model rows stay disabled, including when a
disable races a refresh. A conflicting upstream alias fails instead of changing
which model is served.

When discovery creates a provider-model row for an existing disabled catalog,
the new row remains inactive even when automatic activation is enabled. Repeated
syncs preserve that state; discovery does not override the catalog disable.

A missing Claude model triggers one bounded refresh and one catalog retry.
Concurrent callers share that refresh; successes, misses and failures are
throttled to once per minute per core process. A discovery outage answers 503
for an unresolved model; an unavailable/unpriced model remains a 404. Existing
routes do not wait for discovery. New native models still require approved prices
in the feed; the server never guesses prices from a model family.

Pool selection recognizes the exact Claude Code and Claude Agent SDK identity
blocks. It still enforces organization eligibility and endpoint allowlisting,
and preserves credential rotation, request bytes, model identity, usage limits,
pricing admission and settlement. Recognition is not proof of upstream account
entitlement; Anthropic remains authoritative for each credential's access.

## The client check

`GET /v1/models` answers with `X-Tokevo-Native-Claude-Routing: configured` when
any active Anthropic provider has valid native discovery configuration, and
`unconfigured` otherwise. The header names no provider and proves nothing about
Pool access, feed health or a particular model; inference still checks those.

Before it writes Claude settings or starts Claude, the CLI requires `configured`
for:

- ordinary `tokevo launch claude`;
- orchestration profiles with no model configured;
- ordinary `tokevo config claude`.

A missing or negative header, a rejected login or a network failure stops with an
error, and the CLI never picks a saved fallback model. Explicit catalog launches
(`tokevo launch claude --model <catalog-id>`, or `ANTHROPIC_MODEL` in an
orchestrator profile), explicit model profiles, native Claude auth,
`--model-selection` and `--remove` do not need the header.

Native IDs are case-sensitive. Bare IDs, the `anthropic/` prefix and surrounding
whitespace are accepted, and a verified upstream alias is forwarded as the alias.
A native provider refuses to map an alias to a different snapshot; ordinary
providers may.

## Rolling out

Deploy the backend and configure it before publishing the CLI that depends on it.

1. Save the provider metadata and the affected provider models' prices, limits and
   active states through the admin APIs.
2. Deploy the backend, configure the native provider and its price feed, and sync.
3. Run the client check. It isolates home and settings, supplies stale model
   variables and checks the default, Fable, Sonnet, Haiku and a 1M-context
   selection against a local mock. It calls no provider.

   ```bash
   python tokevo-cli/tests/native_claude_smoke.py --tokevo /path/to/tokevo
   ```

4. Through the deployed environment, test the default selection, an explicit model,
   saved-model reset, an explicit catalog model and an unsupported ID. For each
   JSON and SSE generation, check the model, `X-Tokevo-Credential-Source`, the
   input, output and cache usage, and settlement.
5. Check that Pool rotation works and that another organization cannot use this
   organization's Pool credential.
6. Publish the CLI manifest.

**Rolling back.** Remove only `claude_native_models` from the metadata to stop
discovery. Verified rows stay: restore the saved prices and limits, and disable the
new rows through the model administration APIs. Roll back the backend image and the
CLI manifest together.

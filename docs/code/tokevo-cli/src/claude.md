# tokevo-cli/src/claude

## advanced_mode.rs

Port of lib/claude-advanced-mode.ts: the per-run interactive review of the Claude env plan (timeout, compaction, traffic, betas, attribution header).

### `prompt_numeric_override`

None = agree (leave untouched), Some(None) = disable, Some(v) = custom.

## model_picker.rs

Grouped, labelled rows for the two model pickers (`launch claude` and the per-tier picker in `config`).

A row's group comes from the server when `/v1/models` sends one (the `group: {id, name, order}` object designed for the server). Until a server does, a built-in table groups by vendor, with Codex split out of OpenAI the same way the server's seed patterns do. The server's group order decides the order of the groups; inside a group models sort A→Z (numbers numerically).

An id ending in a bracketed tag (`anthropic/claude-opus-5-5[1m]`) is a published alias: model ids never carry brackets (NormalizeModelKey strips them), and the plain listing shows an alias in place of its model's id.

### `BUILTIN_GROUPS`

Groups for vendors the pickers know, in display order. First match wins.

### `OTHER_GROUP_ORDER`

Unknown vendors sort after every known group, by name.

### `group_for`

The heading a model sits under: the server's group, else the built-in table, else its vendor prefix (`mistral/x` → "Mistral"), else "Other".

### `grouped`

`models` in picker order: by group (order, then name), then A→Z inside each group. The server's listing order comes from admin order numbers that synced rows mostly leave at their default, so inside a group it reads as random; a predictable A→Z order is easier to scan.

### `compare_ids`

A→Z for model ids: case-insensitive, digit runs compared as numbers (`gpt-9` before `gpt-10`), and an alias (`x[1m]`) right after its base `x`.

### `format_context`

A context window the way catalogs write it: `1000000` → `1M`, `1050000` → `1.05M`, `200000` → `200k`, `128000` → `128k`. A binary size (a multiple of 1024 that is not a round thousand) uses binary units, so `131072` → `128k` and `1048576` → `1M`. Below 1000 the count is shown as is.

### `repeats_id`

Whether `name` only repeats the id: the whole id, or the id without its vendor prefix and alias tag (synced rows often carry `claude-fable-5` as the display name of `anthropic/claude-fable-5`).

### `row_label`

One picker row: the id padded to `id_width`, then the display name (when it says more than the id), the context window and an `alias` tag, the last two dimmed. `note` (for example "(saved default)") follows the display name.

### `picker_options`

Select options for `models`, grouped, with `note_for` adding a per-row note. Returns the options and the index of `default_id` among them, if listed.

### `plain`

- `let mut out = String::new();`: style::dim wraps in ANSI codes when colour is on; compare the text.

### `labels_carry_display_name_context_and_the_alias_tag`

- `same.display_name = Some("anthropic/claude-haiku-4-5".into());`: A display name equal to the id is not repeated.
- `let mut synced = model("anthropic/claude-fable-5[1m]");`: Nor is the id without its vendor and alias tag, as synced rows carry.

## model_selection.rs

Port of lib/claude-model-selection.ts: the interactive per-tier catalog model picker used by `config claude --model-selection` and `launch claude --model-selection`.

### `run_claude_model_selection`

- `if config_exists() {`: Persist onto the SAVED config: `config` may be env-synthesized (the TOKEVO_API_KEY/TOKEVO_BASE_URL bypass) and must never overwrite the real credentials on disk.

## pin.rs

Port of lib/claude-pin.ts — Claude Code version pinning.

`tokevo launch claude` runs the standalone Claude Code CLI (`@anthropic-ai/claude-code`). To keep launches on a single Tokevo-vetted build — instead of whatever `latest` happens to be — we pin to an exact version and, by default, hard-reconcile the global install to it on launch.

The pinned version is resolved at runtime in priority order:

1. explicit override (`--claude-version` flag / `TOKEVO_CLAUDE_VERSION`)
2. server manifest field `claude_code_version` (lets the team roll the pin without shipping a new CLI build)
3. baked-in `CLAUDE_CODE_PINNED_VERSION` constant (offline-safe fallback)

The manifest is read from a copy on disk (see `cached_manifest`), so a warm launch resolves the pin without a request; the copy is refreshed in the background. The pin itself is enforced exactly as before on every launch: an installed version that differs from the resolved one is reinstalled before Claude Code starts.

The manifest copy on disk

### `MANIFEST_FETCH_TIMEOUT_MS`

Best-effort manifest fetch must never block a launch for long; the constant fallback covers a slow/absent network.

### `MANIFEST_REFRESH_TIMEOUT_MS`

The background refresh is off the launch path and may take longer.

### `MANIFEST_FRESH_SECS`

A cached manifest younger than this is used with no request at all.

### `MANIFEST_MAX_AGE_SECS`

Older than fresh but younger than this, the cached manifest is used at once and refreshed in the background, so a pin change reaches the next launch. Past this age the launch fetches it first, as with no cache.

### `parse_claude_version`

Extract a clean `x.y.z` from raw `claude --version` output, e.g. "2.1.153 (Claude Code)" → "2.1.153". None when no semver is present.

- `while i < bytes.len() && bytes[i].is_ascii_digit() {`: Skip past this digit run to avoid rematching inside it.

### `match_semver_at`

\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)? anchored at the start of `s`.

### `read_installed_claude_version`

Read + parse the installed Claude Code version, or None when absent.

### `manifest_url`

The pin rides in the release manifest, so it is read from the release source (`crate::release`), whatever API endpoint the CLI is logged in to.

### `ManifestFetch`

What one conditional manifest request returned.

- `NotModified,`: 304: the copy on disk is still current.

### `ManifestFetcher`

`(url, etag of the copy on disk, deadline)` → outcome.

### `Background`

Runs a refresh off the launch path (a thread in production).

### `write_cached_manifest`

Best effort: a copy that cannot be written only costs a request next time.

### `refresh_cached_manifest`

Refresh the copy on disk from the server; returns the manifest now current.

### `cached_manifest`

The manifest for `url`, read from the copy at `path` when there is one.

- A copy younger than [`MANIFEST_FRESH_SECS`]: used, no request.
- Younger than [`MANIFEST_MAX_AGE_SECS`] (or dated in the future): used, and a conditional refresh (`If-None-Match`) is handed to `background`, so a changed pin reaches the next launch without delaying this one.
- No copy, or an older one: fetched now with the usual 2 s deadline; if that fails, the old copy still beats nothing.

### `default_manifest_fetch`

The manifest as this process sees it: resolved once (a prefetch and the pin share it), from the copy on disk when it is usable.

- `std::thread::spawn(refresh);`: The launch waits on Claude Code, so a refresh started here normally finishes during the session; one cut short by an early exit is simply retried by the next launch.

### `prefetch_manifest`

Start resolving the manifest the pin reads, so a request it needs runs alongside the launch's `/v1/models` request instead of after it.

### `resolve_claude_pinned_version`

Resolve the Claude Code version to pin to. Best-effort: any failure to reach the manifest degrades to the baked-in constant so launches stay offline-safe.

### `is_native_claude_install_path`

Whether the `claude` on PATH is a native install. The standalone installer writes ~/.local/bin/claude; older local installs live under ~/.claude/local. A native install shadows `npm install -g`, so when one is active the pin must be reconciled through the native installer to land on the binary that actually runs.

### `install_claude_pinned`

Install/reconcile Claude Code to `version`, targeting whichever install is actually on PATH: the native installer when `claude` resolves to a native install, otherwise `npm install -g`. This is what makes the pin take effect — pinning via npm alone is silently shadowed by a native install at ~/.local/bin/claude, so the just-installed npm copy never runs.

### `PinAction`

- `Ok,`: installed version already matches the pin
- `Installed,`: claude was absent, installed at the pin
- `Reconciled,`: installed version drifted, reinstalled at the pin
- `Skipped,`: pin enforcement disabled, used whatever is installed

### `ensure_claude_at_pinned_version`

Reconcile the global Claude Code install to the pinned version (hard enforcement). `skip` disables enforcement but still installs when nothing is present. Offline inspection is handled before the launch path.

### `ensure_claude_at_pinned_version_with`

- `if opts.skip {`: Enforcement disabled: use whatever is installed, but still bootstrap a missing install (a launch can't proceed with no claude at all).

### `tests`

The manifest copy on disk

### `recording`

A fetcher that records each call's etag and answers `outcome`.

### `inline`

Runs the background refresh inline and counts it.

### `a_cold_launch_fetches_and_keeps_a_private_copy`

- `assert!(read_cached_manifest(&path, "https://other.test/manifest.json").is_none());`: Another URL (another band) never reads this copy.

### `a_stale_copy_is_used_now_and_refreshed_in_the_background`

- `let later = 1_000 + MANIFEST_FRESH_SECS + 5;`: The server moved the pin: this launch still resolves the copy's version, and the background refresh stores the new one.

### `a_copy_past_its_maximum_age_is_fetched_first_and_kept_as_a_fallback`

- `let empty = manifest_cache_path(dir.path(), "https://absent.test/manifest.json");`: Nothing on disk and no server: the caller falls back to the constant.

### `the_cached_pin_is_still_enforced`

- `let dir = tempfile::tempdir().unwrap();`: A copy resolves the pin with no request, and a drifted install is reinstalled before launch exactly as with a live manifest.

## routing.rs

### `probe_native_routing`

A read-only configuration gate; it never chooses a model or writes settings. Entitlement, discovery and billing remain authoritative on the inference path.

- `let shared = fetch_models_listing(`: The launch access probe already asked for this listing; the routing decision reads the same answer rather than a second request.

### `ensure_native_routing`

Configuration/orchestration must not unexpectedly prompt or choose a model.

### `default_for_run`

Inside `tokevo run` a factory starts the agent, so a prompt would wait for a person who is not there. Loki Mode asks for `sonnet`, which is not a catalog id.

## runtime.rs

Port of lib/claude-runtime.ts — the launch env-plan builder. The set/unset symmetry here is load-bearing: a missed unset leaks native Claude auth into router mode (or Tokevo routing into --native). Covered by the tests below, ported 1:1 from tests/claude-runtime.test.ts.

Claude has two authentication routes, with optional catalog model pinning:

- "tokevo": the Tokevo API router (ANTHROPIC_BASE_URL = config.api_endpoint, ANTHROPIC_AUTH_TOKEN = the user's Tokevo key). Claude Code owns model selection, including when the server selects Claude Pool credentials.
- "tokevo models": the same router with explicitly selected catalog models.
- "native":  the user's own local ~/.claude auth (all Tokevo/OTEL env stripped).

There is deliberately NO mode for an arbitrary Anthropic-compatible endpoint with a plain API key: such a gateway is reached via "tokevo" (point the config's api_endpoint at it).

Registers the self-hosted model as a custom model option, which makes Claude Code bypass model-availability validation entirely (so enforceAvailableModels / availableModels can't reject or substitute it) and surfaces it in /model.

Carries tokevo.launch.id (see launch::telemetry) beside any operator attributes; cleared with the rest when a launch exports nothing.

The server folds only delta-temporality metric points; a cumulative sum re-states its running total on every flush and would double count.

### `ModelInfo`

- `pub display_name: Option<String>,`: The row's `display_name` (or `model_display_name`), for the pickers.
- `pub context_length: Option<i64>,`: The row's `context_length` in tokens, for the pickers.
- `pub group: Option<ModelGroup>,`: The server's brand group (`group: {id, name, order}`) when it sends one; the pickers fall back to a built-in vendor table otherwise.

### `ModelGroup`

A picker heading: `key` identifies it, `order` sorts it, `name` is shown.

### `ModelInfo::from_listing_row`

One `/v1/models` row. Rows without a string `id` are skipped; every other field is optional, so an older server still parses.

### `parse_model_listing`

Every row of a `/v1/models` payload that carries an id.

### `ClaudeEnvPlan`

- `pub claude_settings: Option<Map<String, Value>>,`: Top-level keys merged into ~/.claude/settings.json (distinct from claude_settings_env, which is merged into settings.json's `env` block).

### `ClaudeAdvancedEnvOverrides`

Advanced-mode overrides. The outer Option means "leave untouched"; the inner Option means "disable for this run" (the TS undefined/null split).

### `DEFAULT_ANTHROPIC_CONTEXT_WINDOW`

Anthropic's documented context window for the Claude line. The 1M window is a per-request beta opt-in rather than the default, so this is what a Claude model is worth assuming when nothing describes it. It is a floor, not a ceiling: a catalog row or a `/v1/models` row that publishes a larger window is taken ahead of it.

### `tokevo_claude_env_keys`

ANTHROPIC_BASE_URL, auth, every model key, and the per-run tuning vars — everything a Tokevo launch owns and a native launch must strip.

### `encode_uri_component`

encodeURIComponent — escapes everything except A-Za-z0-9 - _ . ! ~ \* ' ( ).

### `build_otlp_headers`

Build the comma-separated OTLP header string used to authenticate telemetry. Client labels remain caller-declared, not authority.

### `build_otel_exporter_env`

Build the standard OTLP exporter env block for clients with exporter support. Configuration alone does not add an exporter to a client.

IMPORTANT: OTEL_EXPORTER_OTLP_ENDPOINT is the \*base\* URL — the OTEL SDK appends the signal-specific path (`/v1/logs`, `/v1/metrics`) itself. The server route is `/v1/telemetry/users/:userId/v1/logs`, so the base must end at the user segment; do NOT append `/v1/logs` here or signals land at `.../v1/logs/v1/logs`.

- `(`: Insights folds delta points only: each flush must carry what happened since the last one, not a running total. Claude Code already exports delta; Pi and Copilot share this block and their SDKs default to cumulative, so the preference is pinned for every client here.
- `(`: Insights (server: client_sessions) reads the session identity Claude Code stamps on every datapoint by default, and derives liveness from the export cadence: 30 s keeps a live session within one missed export of the server's five-minute window. The three include flags add bounded, low-cardinality attributes the server allowlists (launch mode, app version, repository NAME — never the URL). Prompt content stays off HERE: OTEL_LOG_USER_PROMPTS is set only by the launcher, and only after the server confirms the organization switched prompt summaries on (see apply_prompt_capture).
- `(`: The launch id rides on every record as a resource attribute as well as in the export headers, so a record keeps its launch even when a collector in between drops the HTTP headers.

### `catalog_model_id`

The catalog id behind a Claude Code model name: Claude Code's `[1m]` window marker is client-side only (see `claude_code_model_id`), so a user who types `anthropic/claude-x[1m]` still means the catalog row `anthropic/claude-x`. Every metadata lookup and every catalog request goes through this, or the tagged spelling would miss the cached 1M window and pin the 200k built-in.

- `trimmed`: `strip_suffix` only splits on a char boundary; a byte-offset slice would panic on an id whose tail is a multi-byte character.

### `is_anthropic_claude_model`

Whether the id names a model Anthropic publishes, rather than a self-hosted model that merely speaks the Claude protocol. Deliberately narrower than `discovery_covers_model`: that one mirrors Claude Code's substring filter over the picker, while a built-in window is a claim about the model itself and must not be made for somebody else's `claude`-shaped id.

### `get_known_claude_model_metadata`

- `id if is_anthropic_claude_model(id) => DEFAULT_ANTHROPIC_CONTEXT_WINDOW,`: What an Anthropic model falls back to when the deployment describes no window for it anywhere: a catalog row whose `context_length` is NULL omits the field entirely. Anthropic's own default beats leaving the window unset for an id Claude Code has never heard of.

### `get_claude_context_window`

The window to pin, in the order `get_claude_context_source` reports it: the cached value first, then the built-in default. A cached row carrying only `supports_tools` - what a catalog entry with a NULL `context_length` produces - must not shadow the built-in, or the plan claims a `builtin` source with no window to show for it.

### `CLAUDE_CODE_1M_CONTEXT_WINDOW`

The window Claude Code's `[1m]` marker stands for. The marker is a fixed claim, not a scale: Claude Code sizes exactly 1,000,000 tokens for it, so a row publishing anything smaller must stay untagged even when it exceeds the 200k built-in, or the client would size past what the model serves.

### `claude_code_model_id`

Claude Code sizes its context window from the model id, not from the deployment: on a non-first-party base URL it is 200k unless the id carries Claude Code's own `[1m]` marker (the `CLAUDE_CODE_AUTO_COMPACT_WINDOW` pin is only an upper bound).

The marker never reaches the gateway. Claude Code strips it from the model field of every request it builds (in the 2.1.198 build Tokevo pins that is `model:Ju(...)`, where `Ju` is `e.replace(/\[(1|2)m\]/gi,"")`, at all six request sites), and a routed launch with the tagged id answered normally while a direct probe with the same tagged id 404s. The backend therefore does not need to understand the marker; the rewrite stays confined to the env vars Claude Code reads.

The marker is derived from the published window, never from the typed spelling: `anthropic/claude-sonnet-5[1m]` on a 200k row comes back untagged, so the id Claude Code sizes from and the `CLAUDE_CODE_AUTO_COMPACT_WINDOW` pin can never disagree. An Anthropic id whose window is at least 1M is tagged; any other id that carried a marker is returned stripped; an id that carried none is returned exactly as given (the shell-export layer relies on untouched values round-tripping byte for byte).

### `claude_code_model_ids`

`resolve_claude_models` with every tier rewritten through `claude_code_model_id`, so the env pins carry the window marker Claude Code actually reads.

### `upsert_claude_model_metadata`

Store metadata for a model; returns true when the stored value changed.

### `fetch_model_listing_context_windows`

Context windows published by `/v1/models`, keyed by lowercased model id.

The catalog row is enrichment data: when a provider sync never carried a `context_length`, the column stays NULL and the field is omitted from `/v1/models/catalogs/{id}` altogether. The listing is built from the provider models themselves and always carries a window, so it answers what the catalog could not - the common case for Anthropic ids, whose catalog rows are frequently bare.

- `let shared =`: Usually already fetched by the launch access probe: one listing per process, whichever step asks first.

### `listing_context_windows`

The `/v1/models` rows' windows keyed by lowercased id — and, for a row the server lists under a `[1m]` alias, by the catalog id behind it as well. Every lookup goes through `catalog_model_id`, so an aliased row that was keyed only by its listed spelling would never be found. A row listed under the plain id keeps precedence over an alias that strips to the same id.

### `build_claude_model_metadata`

Catalog metadata for one model, with the listing standing in for a window the catalog row does not publish. `listing` is a lazily filled cache: a hydrate run makes at most one `/v1/models` request however many ids it covers, and none at all while every catalog row carries its own window.

### `hydrate_claude_model_metadata`

Fetch+cache metadata for each model id; returns true when anything changed.

### `discovery_covers_model`

Whether Claude Code's gateway model discovery will surface this model.

Discovery fetches `{ANTHROPIC_BASE_URL}/v1/models?limit=1000` and narrows the response with `data.filter(m => /(claude|anthropic)/i.test(m.id))` before anything is cached or shown; a row that fails it never reaches the picker. The predicate reads the `id` field only, as a case-insensitive substring, so the two `contains` below are the same test and not an approximation of it. Mirrored here so Tokevo knows whether the catalog supplies a model's picker row or whether it has to pin the model by hand.

Read out of the shipped client, Claude Code 2.1.270. It is a client-side filter with no published contract, so re-read it when the picker starts disagreeing with `discovery_covers_only_the_ids_claude_code_keeps`.

### `build_tokevo_model_env`

Map the resolved self-hosted models onto the Claude Code model env vars.

When the catalog model is one discovery covers, Tokevo pins the default and nothing else: Claude Code reads the id, label and description of every other row straight from `/v1/models`, so a tier var here would only duplicate a row discovery already produced. `resolve_claude_models` fans the default model into every tier the config leaves unset, and emitting those copies is what gave `/model` four identical rows — so a tier is emitted only where the user configured something genuinely different.

A model discovery drops (a self-hosted, non-Claude id) still needs every tier pinned by hand: the proxy serves only that model, and an unpinned tier would fall back to a built-in id it cannot serve.

- `let discovered =`: Without a default there is no session model for discovery to stand behind, so the tiers are pinned the old way rather than left to a built-in id.
- `pin_tier(`: Fable is the one tier with an availability gate in front of it, and on any non-first-party base URL that gate answers yes only while ANTHROPIC_DEFAULT_FABLE_MODEL is set. So an unset var does not leak a built-in Fable id to the proxy the way an unset opus or sonnet var would — it withdraws Fast mode instead. Keeping the opus alias here leaves those launches exactly as they were; the discovered branch drops it, because a catalog Tokevo cannot read has no Fable model to name and advertising the opus model under that tier misnames it.
- `if !discovered && has_value(&models.default_model) {`: Registering the model as a custom option makes Claude Code bypass model-availability validation for it. Discovery already does that for the rows it returns, and the option's name would be the raw id — a worse label than the display name the catalog publishes.

### `GATEWAY_HINT_HEADERS_ENV`

Claude Code's switch for the `x-claude-code-*` gateway hint headers.

### `TOOL_SEARCH_ENV`

Claude Code's tool-search switch (`true`, `false`, `auto`, `auto:N`).

### `tool_search_supported`

Whether every model this session can send is a Claude model, the only ones Tokevo is known to serve tool search for.

### `env_lookup`

The process environment, as the lookup a routed launch reads the operator's own Claude Code switches through.

### `operator_value_or`

A routed launch's default for a Claude Code switch, unless the operator's own environment already sets one: an explicit value (for example `0` to opt out) is kept, so the launcher never overrides a deliberate choice.

### `PROMPT_CACHE_1H_COST`

What opting in to the one-hour prompt cache costs, shown wherever the setting is described.

### `prompt_cache_ttl_settings`

The prompt-cache TTL keys for the per-run `--settings` file. Empty unless the user opted in with `claude_prompt_cache_1h`, so a default launch keeps Claude Code's own choice, which is 5 minutes on an API key. When opted in, the main conversation is cached for one hour and the subagents are pinned to five minutes: they are short-lived and rarely resumed, so a 1h write would cost more for nothing. Claude Code's own CLAUDE_CODE_PROMPT_CACHE_TTL / CLAUDE_CODE_SUBAGENT_PROMPT_CACHE_TTL environment variables still take precedence over these settings.

### `build_claude_env_plan_with`

build_claude_env_plan with the environment the operator's own switches are read from, so a test does not depend on the shell it runs in.

- `let pin_models = mode == ClaudeMode::TokevoModels;`: A saved default (including one selected during auth) is not consent to replace Claude Code's model selection on an ordinary router launch.
- `(`: Client label and launch id on every inference request; the same id is on the telemetry exports below, which is how Insights joins them.
- `(`: Let Claude Code populate /model from the Tokevo catalog instead of its built-in model list. It reads {ANTHROPIC_BASE_URL}/v1/models and takes each row's id, display_name and description, so the picker shows what this deployment actually serves without Tokevo pinning or hardcoding any model id. Needs ANTHROPIC_BASE_URL set to a non first-party host and a bearer token, which a routed launch always has.
- `env.insert(`: Gateway hint headers on every request: x-claude-code-request-class (main or subagent), -agent-id, -agent-type, -prompt-id (shared by a turn and its subagent calls) and -prev-tool-durations. Tokevo can attribute a subagent's requests to its turn and tell a client retry from a new prompt without reading the body. Headers only: the body is unchanged.
- `let model_env = build_tokevo_model_env(&claude_code_model_ids(config, &models));`: Pin Claude Code to the configured self-hosted model(s) so requests route to the right model through the proxy instead of Claude Code's built-in default.
- `if tool_search_supported(pin_models, &models) {`: Tool search: Claude Code turns it off whenever ANTHROPIC_BASE_URL is not Anthropic's, so every MCP tool definition is resent on every turn. Tokevo's Claude path forwards the tool_reference blocks it needs, so it is turned back on where the session's models are all Claude models: an unpinned launch (discovery offers only Claude rows) or pinned models discovery covers. A catalog model behind another dialect keeps Claude Code's default, since its upstream may not accept deferred tools.
- `let mut claude_settings = Map::new();`: Self-hosted models aren't in Claude Code's known/available list. Disable availability enforcement so a configured `availableModels` allowlist can't reject or silently substitute the self-hosted model with a default tier model (e.g. opus). Harmless on versions predating the setting.
- `let operator_opt_in = lookup("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC")`: The saved opt-in, or the operator's own `1`/`true` in the launching shell. The shell form is the only way to opt in under the TOKEVO_API_KEY + TOKEVO_BASE_URL bypass, which has no saved file.
- `let user_id = config.user_id.clone().filter(|id| has_value(id));`: Set OTEL env vars for telemetry capture. This sends Claude Code's structured telemetry (logs + spans) to the server so usage is recorded without capturing raw request bodies.
- `let unpinned_model_keys: Vec<&str> = TOKEVO_CLAUDE_MODEL_ENV_KEYS`: Clear only the model keys we did NOT pin above, so stale values from the user's shell can't leak in for any tier left unset (e.g. when the config has no default model at all).
- `unset_env.push("ANTHROPIC_API_KEY".to_string());`: Bearer auth is sufficient for the gateway. Setting both auth variables triggers Claude Code's conflicting-credentials warning.
- `unset_env: if user_id.is_some() {`: Model keys are pinned in `env` above; unset_env only clears native-auth keys plus any model tiers we couldn't resolve. When telemetry is disabled, also unset any OTEL vars the user's shell may have set so stale endpoints don't leak in.

### `get_agent_type_default_models`

- `_ => None,`: Claude and Codex use their own model selection by default.

### `posix_single_quote`

Quote a value for a POSIX shell (bash/zsh/sh): wrap in single quotes and close-escape-reopen any embedded single quote. Nothing inside a POSIX single-quoted string is special, so this is total — there is no input that escapes it.

### `fish_single_quote`

Same for fish, whose single-quoted strings differ from POSIX in one way: backslash and single quote are the two characters it still honours, both escaped with a backslash.

### `shell_quote_for`

Quote for whichever shell the profile belongs to.

### `build_claude_shell_exports`

- `for key in TOKEVO_CLAUDE_MODEL_ENV_KEYS {`: The `[1m]` marker is a Claude Code convention, and only the pinned Claude Code build is known to strip it before the request leaves the client. A shell profile is inherited by every process the user starts (SDKs, curl scripts, an unpinned Claude Code), and the gateway rejects the tagged spelling, so the persisted exports carry the catalog id. The spawned-session env from `tokevo launch claude` keeps the marker.
- `let trimmed = value.trim();`: Only a value that actually carries the marker is rewritten; everything else keeps its bytes, whitespace included.
- `use crate::launch::telemetry::{LAUNCH_HEADER, LAUNCH_RESOURCE_ATTRIBUTE};`: The block outlives this command, so the launch id is left out of the headers and the resource attributes. Default tags stay.
- `let rendered = if key == "ANTHROPIC_AUTH_TOKEN" || key == "ANTHROPIC_API_KEY" {`: Every value here is quoted, not interpolated. These statements are appended to ~/.bashrc / ~/.zshrc / config.fish, so they are re-read by every new shell — and the values are not all ours to trust: ANTHROPIC_BASE_URL is config.api_endpoint, and the model ids come verbatim from whatever /v1/models returned (auth.rs takes model["id"] as-is, and --api-url lets a caller choose that server). The TS original rendered these as "{value}", where a model id containing a double quote could close the string and run the rest as shell code on every new terminal. Single-quoting is total, so no model id can do anything but be a model id.

  token_expression is our own literal — a jq command substitution that has to stay unquoted to execute.
- `let rest = value.split_once(',').map_or("", |(_key, rest)| rest);`: The exporter authenticates with the same key, so it is read from the config like the token above and never written here.

### `a_plainly_listed_row_beats_an_alias_that_strips_to_the_same_id`

- `let payload = serde_json::json!({"data": [`: And the other order.

### `prompt_cache_1h_is_opt_in_and_keeps_subagents_at_five_minutes`

The 1h prompt cache is an explicit opt-in. A default launch writes no TTL at all, so Claude Code keeps its own 5m default on an API key; an opted-in launch caches the main loop for 1h and pins the subagents to 5m, in the per-run settings file rather than the env.

- `assert!(!plan.env.contains_key("ENABLE_PROMPT_CACHING_1H"));`: ENABLE_PROMPT_CACHING_1H would move the subagents to 1h too.
- `let native = build_claude_env_plan(ClaudeMode::Native, Some(&config));`: Native launches use the client's own configuration unchanged.

### `routed_launches_send_gateway_hint_headers_and_native_ones_do_not`

- `assert!(!native`: A native launch leaves the operator's own setting alone.

### `tool_search_is_on_where_every_session_model_is_a_claude_model`

- `let plan = build_claude_env_plan(ClaudeMode::Tokevo, Some(&base));`: Unpinned: Claude Code picks from discovered Claude rows only.
- `let mixed = TokevoConfig {`: A Claude default with a non-Claude subagent tier is mixed: off.

### `ordinary_router_launch_leaves_claude_pool_models_unpinned`

- `let mut config = make_config();`: Simulate a user who previously configured every tier for Tokevo.

### `pins_the_configured_self_hosted_model_in_tokevo_proxy_mode`

- `assert_eq!(plan.env["ANTHROPIC_MODEL"], "minimaxai/minimax-m2.1");`: The self-hosted model must be requested by name on every tier (and subagents), otherwise Claude Code sends its built-in default (opus) to the proxy, which can't serve it.
- `let mut expected: Vec<String> = NATIVE_CLAUDE_AUTH_ENV_KEYS`: Model keys are pinned in env, so they are no longer unset; only native auth (and OTEL when telemetry is off) remain cleared.

### `clears_model_tiers_it_cannot_resolve_in_tokevo_proxy_mode`

- `let mut expected: Vec<String> = NATIVE_CLAUDE_AUTH_ENV_KEYS`: With nothing to pin, every model key is unset so stale shell values can't leak into the agent.

### `discovery_covers_only_the_ids_claude_code_keeps`

- `for id in [`: Mirrors Claude Code's own filter over the rows /v1/models returns: `data.filter(m => /(claude|anthropic)/i.test(m.id))`. Anything it drops never reaches the picker, so build_tokevo_model_env has to pin that model's tiers by hand instead of leaving them to the catalog.
- `"ANTHROPIC/CLAUDE-OPUS-5",`: Unanchored: the pattern is tested against the id anywhere in it, not as a prefix. These are the cases that tell a substring test apart from a stricter one, and a drift either way breaks here.
- `"anthr0pic/clade-opus",`: Neither word appears, however Anthropic-adjacent the name looks.

### `a_discovered_model_pins_the_default_and_leaves_the_picker_to_the_catalog`

- `let mut config = make_config();`: One catalog model fanned across every tier by resolve_claude_models. Emitting a var per tier is what rendered /model as four identical rows; discovery already publishes those rows from /v1/models.

### `a_discovered_model_still_pins_the_tiers_the_user_set_differently`

- `assert_eq!(`: Subagents inherit the sonnet tier, which here is a real choice.

### `a_model_discovery_drops_keeps_every_tier_pinned_by_hand`

- `let models = ClaudeResolvedModels {`: Claude Code filters non-Claude ids out of /v1/models, so a self-hosted catalog gets no picker rows at all: leaving a tier unpinned would send a built-in id the proxy cannot serve.

### `an_unset_default_still_pins_the_tiers_it_can_resolve`

- `let models = ClaudeResolvedModels {`: No session model means nothing for discovery to stand behind, so the configured tiers are pinned by name as they always were.

### `tags_anthropic_ids_with_a_published_1m_window_for_claude_code`

- `let mut config = make_config();`: Claude Code decides 200k vs 1M from the id alone; the env window pin is only a cap. An Anthropic row whose catalog window is 1M must reach Claude Code as `<id>[1m]` or /context stays at 200k.
- `config.set_model_metadata(`: Sonnet has no cached window: it falls back to the 200k built-in and must stay untagged. The self-hosted haiku id is never tagged, even with a 1M window on record.
- `assert_eq!(`: A hand-typed marker on a 200k row is a claim the catalog does not back: it is dropped so the id and the window pin agree. The same goes for a marker on a self-hosted id.
- `assert_eq!(`: Untagged ids round-trip byte for byte; a tagged id is normalised.
- `config.set_model_metadata(`: A window above 200k but below 1M is not what the marker claims.
- `assert!(!plan.env.contains_key("ANTHROPIC_DEFAULT_OPUS_MODEL"));`: Opus equals the default, so discovery covers it and no tier var is emitted; the differing tiers keep their own (untagged) ids.
- `assert_eq!(`: The plan still reports the catalog id; only the env pins are tagged.

### `a_hand_typed_1m_marker_still_reads_the_catalog_row`

- `assert_eq!(`: `--model anthropic/claude-x[1m]` is the same catalog model; the stored window, the built-in fallback and any catalog request must all key on the untagged id, otherwise the tagged spelling pins 200k.
- `assert_eq!(`: Byte-offset slicing would panic here: the tail is multi-byte.
- `let mut fresh = make_config();`: Writing through the tagged spelling lands on the untagged key.

### `shell_profile_exports_never_persist_the_1m_marker`

- `let mut config = make_config();`: The spawned-session env carries the marker; the profile written by `tokevo config claude` must not, because every process the user starts inherits it and only Claude Code strips it on the wire.

### `falls_back_to_the_anthropic_default_when_nothing_describes_the_model`

- `let mut config = make_config();`: The deployment's catalog row for this model carries a NULL context_length, so nothing was ever cached for it. Claude Code would otherwise size its own auto-compact window for an id it does not know.

### `the_builtin_default_covers_anthropic_ids_and_only_those`

- `for id in [`: Someone else's Claude-shaped id is not Anthropic's model, and a guessed window would be worse than none.

### `hydrate_takes_the_window_from_the_listing_when_the_catalog_omits_it`

- `let listing_hits = Arc::new(AtomicUsize::new(0));`: `model_catalogs.context_length` is nullable and serialised with `omitempty`, so a row that was never enriched simply has no window. `/v1/models` is built from the provider models instead and does.
- `"anthropic/claude-opus-5".to_string(),`: Repeated ids resolve from the one listing fetch, not another.
- `assert_eq!(`: The published window wins over the built-in default, not the reverse.

### `a_cached_row_without_a_window_does_not_shadow_the_builtin`

- `let mut config = make_config();`: What a catalog row with a NULL context_length caches: supports_tools and nothing else. The source and the window must agree about it.

### `every_set_key_is_absent_from_unset_and_vice_versa`

- `for (mode, config) in [`: Symmetry invariant: a key never appears in both env and unset_env.

### `shell_exports_include_native_auth_unsets_before_tokevo_exports`

- `assert!(!lines.contains(&"unset ANTHROPIC_MODEL".to_string()));`: The self-hosted model is pinned, so it is exported (not unset).

### `a_hostile_model_id_cannot_escape_the_profile_string`

A model id is whatever /v1/models said it was, and these statements get appended to a shell profile that every new shell re-reads. The TS original rendered them as "{value}", so an id carrying a double quote closed the string and the rest ran as shell code — persistent execution from a hostile or MITM'd API, or any `--api-url` a user was talked into.

The property that matters: the rendered value is one single-quoted string whose contents, unescaped, are exactly the input. Then no metacharacter in it — ", `, $(), ;, |, newline — is ever shell syntax.

- `let rendered = line`: Isolate the rendered value: `export K=<v>` or `set -gx K <v>`.
- `let body = &rendered[1..rendered.len() - 1];`: Unescaping the body must give back exactly the input — proof that nothing was dropped and nothing extra can be parsed.
- `let bare_quote = if shell == "fish" {`: And the body cannot contain a bare quote that ends it early.
- `body.replace("'\\''", "").contains('\'')`: POSIX: every ' must appear exactly as the '\'' sequence.

### `single_quotes_inside_values_are_escaped_per_shell`

A single quote inside the value is the one character that needs work: POSIX closes-escapes-reopens, fish backslash-escapes.

### `PROMPT_SUMMARIES_FEATURE`

Feature key the server exposes on GET /v1/me/org-features when the active organization opted into Insights prompt summaries.

### `DATA_CAPTURE_FEATURE`

Feature key the server exposes on GET /v1/me/org-features when the active organization records requests and responses (data capture, §6.2).

### `prefetch_prompt_capture_enabled`

Start the org-features read in the background so it overlaps the launch's other requests; [`fetch_org_features`] joins it.

### `OrgFeatures`

The organization switches a launch acts on, read from one GET /v1/me/org-features. Every field defaults to OFF.

### `fetch_org_features`

Ask the server for the active organization's launch-relevant features. Best effort with a short timeout: any failure reads as all OFF, so prompt text is never exported on a guess and a launch is never blocked.

The answer is read once per process ([`crate::http::shared_get`]), so the capture notice and the prompt-summaries decision cost one request, and is never stored on disk: an organization that turns a switch off is obeyed by the next launch.

### `fetch_prompt_capture_enabled`

Ask the server whether the active organization opted into prompt summaries (see [`fetch_org_features`]).

### `apply_prompt_capture`

Apply the organization's prompt-summaries decision to a Claude env plan: ON exports the prompt body on `user_prompt` telemetry records (OTEL_LOG_USER_PROMPTS=1); OFF makes sure a stale shell value cannot turn it on behind the organization's back.

## settings.rs

Per-run Claude settings preserve global/project files and isolate credentials.

### `take_settings`

Used only inside `tokevo run`. Claude Code takes one `--settings`, and a factory may already pass one with hooks or permissions. Theirs stay; Tokevo's own keys and `env` values win, because they decide where the requests go. `prepare` calls it for every launch, but outside a run `validate_args` has already refused the option.

### `validate_args`

- `if args`: Tokevo consumes the first separator; a second -- is passed to Claude and still ends its option parsing. Before that marker a whole prompt token equal to --settings is ambiguous with the reserved option: use stdin or the client's remaining separator for such literal text.

### `prepare`

- `if !env.contains_key("ANTHROPIC_BASE_URL") {`: Native mode uses the client's own configuration unchanged.
- `for key in unset {`: Settings env values can otherwise reintroduce an inherited route or token after process-environment cleanup. Empty strings disable those stale values.

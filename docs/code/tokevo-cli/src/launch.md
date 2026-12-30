# tokevo-cli/src/launch

## adapter.rs

The registry of clients `tokevo launch` installs through npm when they are missing.

### `AgentName`

Clients installed on demand. Claude Code is pinned separately (claude/pin.rs).

### `AgentInstall`

- `pub version: &'static str,`: The exact npm version installed when the client is missing, so a fresh machine does not pick up whatever `latest` is that day. An existing install is never changed. Bump with the upstream release after checking it still launches; see the tokevo-tool-integration skill.

### `agent_install`

The npm package + binary for a non-Claude agent (single source of truth for ensure_agent_installed). Claude is version-pinned/reconciled separately (see claude/pin.rs) rather than installed on demand.

Pins other than Codex's were npm `latest` on 2026-11-10.

- `version: "0.2.2-rc.1",`: DeepSeek publishes only release candidates; this is npm `latest`.

## agents.rs

Pi configuration merging and OpenCode process-local configuration. Codex per-invocation configuration lives in codex.rs.

Pi config (models.json + settings.json under ~/.pi/agent)

OpenCode process-local configuration

### `build_client_otel_env`

Exporter configuration for clients that share Claude Code's OTLP shape (http/json, logs + metrics): Pi and Copilot. OpenCode and OMP take the generic block from telemetry::exporter_env instead.

### `build_opencode_otel_env`

The OpenCode exporter block: OpenCode's `experimental.openTelemetry` emits spans only, over http/protobuf, so that is the one exporter switched on.

### `write_pi_models_json`

Merge the tokevo provider entry into ~/.pi/agent/models.json without clobbering other providers or the person's comments.

Pi's models.json schema: `reasoning` is a boolean flag (does the model emit reasoning/thinking?), NOT an effort string. `apiKey` is the \*name\* of the env var Pi reads at runtime — NOT a "$VAR" literal (a "$" prefix makes Pi send the literal string as the bearer token → 401).

### `write_if_changed`

Pi's files are replaced atomically, through a symlink to the file it names. An identical file is left alone so Pi's watcher is not woken for nothing. Pi resolves `$VAR` header templates but throws when the variable is unset, so a native start would fail on an env reference; models.json keeps the literal launch id and still changes every launch, while settings.json is now stable.

### `build_opencode_config`

- `let base_url = format!("{}/v1", normalize_api_endpoint(api_endpoint));`: opencode provider schema: API key + base URL live under `options`, and string values interpolate env vars via {env:VAR}. Use the openai-compatible SDK (/v1/chat/completions) since that's what Tokevo's /v1 serves. The image modality is declared so opencode lets the user attach images; models that can't take images degrade server-side via the chat image-vision fallback.
- `"experimental": {"openTelemetry": true},`: OpenCode's OTel support is behind this flag; the exporter itself is configured through the OTEL_\* environment the launcher sets.

### `merge_opencode_launch_config`

Inline configuration has higher precedence than project JSON/JSONC. Preserve unrelated inline settings as well, and refuse malformed input before launch.

### `pi_config_writes_are_merge_preserving`

- `let path = dir.path().join("settings.json");`: The same selection again leaves settings.json untouched.

## args.rs

Port of parseClaudeLaunchArgs + REMOVED_FLAGS from commands/launch.ts — the hand-rolled launch argv parser. `tokevo launch` bypasses clap entirely (main.rs pre-dispatches), exactly like the TS bypassed commander via allowUnknownOption + passThroughOptions: known launch flags are extracted wherever they appear before a bare `--`, everything else passes through to the agent verbatim.

### `ClaudeLaunchOptions`

- `pub model_picker: bool,`: Bare `--model` with no value: interactively pick from the routed catalog.
- `pub claude_version: Option<String>,`: Override the pinned Claude Code version (also via TOKEVO_CLAUDE_VERSION).
- `pub no_pin_claude: bool,`: Skip Claude Code version reconcile; use whatever is installed.
- `pub tags: Vec<String>,`: Raw `--tag` values in order (repeatable, each may be a comma list); normalised once by `telemetry::init_attribution`. Any agent.
- `pub capture: Option<super::telemetry::CaptureMode>,`: `--no-capture` (off) or `--capture=off|metadata`. Any agent.

### `REMOVED_FLAGS`

Flags that used to select a client-side agent pool or attach a board issue to the session. The pool is now a server-side credential source, so its flags explain that; the issue flags are plain removals. Either way: fail fast with the reason instead of silently leaking the flag into the agent's own argv.

### `parse_launch_invocation`

Parse a full `tokevo launch …` invocation: the first token that is not a recognized launch flag (or a flag's value) and doesn't start with `-` becomes the tool, mirroring commander's positional handling under enablePositionalOptions + passThroughOptions.

### `parse_core`

- `let mut i = 0;`: Commander accepted both `--flag value` and `--flag=value`; matching tokens exactly would drop the whole `--model=foo` token into passthrough, silently ignoring the pin and handing the agent a foreign argument. Split the equals form up front so the match arms below see the bare flag, and remember the inline value so a flag can take it without consuming the next token.
- `"-pool" => errors.push(`: Single-dash forms were never valid; they used to leak into the agent's argv. Fail fast with the canonical guidance instead.
- `Some(value) => options.model = Some(value),`: `--model=` with an empty value is a value, not a picker request — commander treated it the same way.
- `None => match before_separator.get(i + 1) {`: Value is optional: a bare `--model` opens the interactive picker for the routed catalog.
- `if extract_tool && tool.is_none() && !token.starts_with('-') {`: Unrecognised: hand the agent the token exactly as typed, equals form included.

### `accepts_the_equals_form_of_value_taking_flags`

- `let result = parse_claude_launch_args(`: Commander parsed `--flag=value`; matching tokens exactly used to drop the whole token into passthrough, silently ignoring the pin.

### `equals_form_still_finds_the_tool_and_removed_flags`

- `let (tool, parsed) =`: A tool positional after an equals-form flag must still be the tool, not swallowed as that flag's value.
- `let result = parse_claude_launch_args(`: Removed flags fail fast in the equals form too, and must not eat the following token as their value.

### `equals_tokens_the_parser_does_not_own_pass_through_verbatim`

- `let result = parse_claude_launch_args(`: An agent flag that happens to use the equals form must reach the agent exactly as typed.

### `collects_repeated_and_equals_form_tags_for_any_agent`

- `assert_eq!(parsed.passthrough_args, args(&["exec", "hi"]));`: Codex's own `-p` is --profile; a native subcommand is the realistic tail.

## client_versions.rs

The client versions each launcher was last reviewed against, and the launch-time probe that compares them with what is installed.

Claude Code is pinned and reconciled (`crate::version`). Codex CLI is installed at its `reviewed` version when missing ([`CODEX_CLI_PINNED_VERSION`]) but an existing install is left alone, and the desktop apps update themselves, so for those the launcher can only report drift: a version below the floor gets a warning, one newer than the review gets a note. Nothing here blocks a launch.

Bump a `reviewed` value only after re-running the upgrade checklist in `.agents/skills/tokevo-tool-integration/SKILL.md`. The scheduled `client-upstream-watch` workflow reads these literals, so keep each one a quoted string on its own `reviewed:` / `floor:` line.

### `ReviewedClient`

- `pub reviewed: &'static str,`: The version whose source/bundle the integration was last checked against.
- `pub floor: &'static str,`: The oldest version the launcher's settings are known to work with.

### `CODEX_CLI`

`@openai/codex`. The floor is the first release with `features.unbounded_connection_retries` (absent at rust-v0.140.0, present at rust-v0.150.0), which `codex::overrides` turns off. Source last reviewed at 0.160.0; 0.162.1 (2026-10-15), 0.163.0 (npm `latest` on 2026-10-21) and 0.167.0 (npm `latest` on 2026-11-10) were pinned without re-running the checklist.

### `CODEX_CLI_PINNED_VERSION`

The `@openai/codex` version a launch installs when Codex is missing: the reviewed release, so a fresh machine does not pick up whatever npm `latest` is that day.

### `CODEX_APP`

The `OpenAI.Codex` desktop package (shown as ChatGPT). Its bundled CLI is what reads `config.toml`: 26.915 bundles 0.155.0-alpha.9.2, the macOS 26.928 build bundles 0.159.2. The floor is the oldest build validated on Windows. Bundle last reviewed at 26.930.2377.0; 26.1007.9446.0 (2026-10-15) and 26.1103.7773.0 (2026-11-10) were pinned without a re-review.

### `CLAUDE_DESKTOP`

Claude Desktop, whose third-party profile Cowork runs on. The 2.x loader was reviewed on 2.9939.4 and 2.19675.0; the floor is the first 2.x build seen running the Tokevo profile (2.7032.0). 2.37337.1 (2026-10-15) and 4.23118.1 (2026-11-10, a new major) were pinned without re-reading the bundle. 5.11492.5 (2026-11-15) had its bundle re-read and was verified live on Windows: the Tokevo profile loaded, `/v1/models` filled the picker, and Chat and Cowork requests completed through the gateway. That review found sealed profile secrets and the `chatTabEnabled` → `desktopHome` rename.

### `Drift`

- `Supported,`: Same release line as the review, or between the floor and the review.
- `Newer,`: Newer than the reviewed release; expected between reviews.
- `BelowFloor,`: Older than the floor; some managed settings may be ignored.
- `Unknown,`: The installed version could not be read or parsed.

### `compare`

Dotted numeric comparison; a `-alpha` style suffix is ignored.

### `message`

The one line a launch prints about `installed`, if any. Warn-only by design: the caller logs it and carries on.

### `check_line`

The preflight line `--check` prints. It names the reviewed version only: offline inspection never runs the client to read its version.

### `codex_cli_version`

`codex --version` prints `codex-cli 0.160.0`.

### `parse_codex_cli_version`

The version in `codex --version` output already captured by the launch's install check, so the client is not started a second time to read it.

### `desktop_version`

The installed version of a desktop app: the MSIX package version on Windows, `CFBundleShortVersionString` of the bundle with `bundle_id` on macOS. Package and bundle names are fixed metadata, never user input.

### `bundle_version`

The version of an Info.plist (as JSON) only when it is the expected app: the classic ChatGPT app (`com.openai.chat`) also installs as ChatGPT.app.

## codex.rs

Per-invocation provider overrides preserve the user's home, sessions and tools.

### `quoted`

- `serde_json::to_string(value).expect("string serializes")`: JSON strings are TOML basic strings for these scalar config values.

### `REQUEST_MAX_RETRIES`

Codex's request layer retries 5xx and transport errors (never a 4xx), and its stream layer re-sends the whole turn after any `UnexpectedStatus`, which Codex files 401, 402, 404, 422, 502, 504 and most 403 and 503 under. Its defaults (4 and 5) turn one refusal into up to 30 POSTs. With these a 4xx costs 3 POSTs and a 5xx (1+1)x(1+2) = 6; the gateway and core already retry and fail over between upstreams. Every 429 stays final (one POST). Since Codex 0.158 both layers also sleep until a response's `Retry-After` deadline, so the POST counts hold but a 503 with `Retry-After: 5` now holds a turn about 25 s (reviewed on 0.160.0; `docs/codex-cli.md`).

### `STREAM_IDLE_TIMEOUT_MS`

Core's `STREAM_IDLE_TIMEOUT` default (300 s): core already cuts an upstream that stays silent this long, so a longer client wait only holds a dead socket and a shorter one would cut streams core still keeps.

### `CONTENT_EXPORT_KEYS`

`otel.*` switches that export model output or reviewer text. Pinned off.

### `MEMORY_MODEL_KEYS`

`memories.*` model roles that default to OpenAI-only ids.

### `TOOL_ENV_SECRETS`

Variables a launch puts in Codex's environment that hold the Tokevo key. Codex passes its whole environment to shell tools by default (`shell_environment_policy.ignore_default_excludes` defaults to true), so a model running `env` would read the key into the conversation, the session files and the `codex.tool_result` telemetry.

### `provider_retry_settings`

The retry keys of a Tokevo provider table, shared with the Codex app.

### `overrides`

The `-c key=value` assignments one Codex launch carries. `prompt_capture` is the organization's Insights prompt-summaries decision, fetched from the server by the caller: ON lets Codex put the prompt body on its `codex.user_prompt` log record, OFF keeps prompt text on the machine.

- `let mut headers = format!(`: Client label, launch id, then the tag / capture headers when this launch carries them.
- `"features.unbounded_connection_retries=false".into(),`: On by default, this retries a refused or reset connection forever ("Reconnecting... waiting for network"), so a gateway deploy hangs `codex exec` instead of failing it. The feature is global to Codex, which is why only this per-launch override turns it off; the Codex app's persistent config.toml keeps it (see docs/codex-app.md).
- `for key in CONTENT_EXPORT_KEYS {`: Codex 0.158 added two opt-in log events that carry content: the final agent answer (up to 64 KiB) and the Guardian reviewer's rationale. Only the organization's prompt-summaries decision may send content to Tokevo, and it covers prompts only, so both stay off whatever the user's own config says. Older Codex ignores the unknown keys.
- `for key in MEMORY_MODEL_KEYS {`: Memory extraction and consolidation otherwise ask for OpenAI-only ids (`gpt-5.6-luna`, `gpt-5.6-terra`) on this provider.
- `for (field, signal) in [("exporter", "logs"), ("metrics_exporter", "metrics")] {`: Logs carry the session events Insights folds and metrics carry token usage; Codex spans carry nothing Insights reads, so that exporter stays off.

### `catalog_context_window`

The catalog's context window for `model`, from the `/v1/models` listing the launch already fetched: an exact id first, then a case-insensitive one.

### `tool_env_policy`

Keep `TOOL_ENV_SECRETS` out of the environment Codex gives shell tools, without replacing the user's own policy. Codex config layers merge `shell_environment_policy` in one of two mutually exclusive shapes: the `filters` table, or the legacy `exclude` / `include_only` lists. Writing the other shape displaces the user's (codex-rs/config/src/merge.rs, same in 0.155 and 0.160), so this follows whichever shape the user's `config.toml` already uses and, for the legacy list, re-sends their entries with ours appended. A project-level `.codex/config.toml` policy is not read here; see docs/codex-cli.md.

### `model_metadata_overrides`

Codex has no metadata for most Tokevo catalog ids and falls back to a 272,000-token window, so it compacts too late for a smaller model (and warns). An id whose last path segment matches a built-in model (`openai/gpt-5.5`) instead inherits that model's metadata and limit: Codex matches the longest built-in prefix after stripping one `namespace/` (models-manager `manager.rs`, 0.156.1–0.160.0). Built-ins change between releases (0.158 dropped `gpt-5.4`). Codex reads `model_context_window` and `model_auto_compact_token_limit` (codex-rs/config/src/config_toml.rs) and applies them on top of either (models-manager `with_config_overrides`), capped at the matched model's maximum. The limit mirrors Codex's own default of 90% of the window. A full `model_catalog_json` would replace the fallback, but every entry must carry Codex's complete base instructions, so Tokevo does not write one.

### `ModelSource`

Where the model a Codex launch requests comes from.

- `ClientArgs,`: `-m`/`--model` or `-c model=` after `--`: the user's explicit choice.
- `Launch,`: The launch's `--model`, picked or saved default model.
- `Profile(String),`: `profiles.<name>.model` of Codex's active profile.
- `UserConfig,`: `model` in Codex's own `config.toml`.

### `override_string`

A `-c key=value` value as Codex reads it: TOML when it parses, otherwise the literal text.

### `client_model_args`

The model and profile choices in the client arguments after `--`.

### `names_model`

Whether the client arguments after `--` already choose a model.

### `bare_key`

A profile name `-c` can address: Codex splits override keys on dots.

### `resolve_model`

Codex picks its model as `--model` > the active profile's `model` > the merged `model` key, where `-c` overrides beat `config.toml` (codex-rs core config, 0.150–0.160). An active profile with a `model` would therefore beat the launch's own `-c model=`, so the launch also overrides that profile's model unless the user chose one after `--`.

### `requested_model`

The model this Codex launch will actually request and where it comes from; `None` leaves Codex on its built-in default.

### `unlisted_model_message`

Why a launch refuses a model Codex would take from a saved setting the catalog no longer lists: every request would answer "model not found".

### `launch_plan`

`context_window` is the selected model's catalog context length when the launch's `/v1/models` probe returned it; `None` keeps Codex's fallback. `user_config` is the user's `CODEX_HOME/config.toml`, read to merge the tool-environment exclusion into their own policy and to keep an active profile's `model` from replacing the launch model.

Every launch carries non-`features.*` `-c` keys. Since Codex 0.157 the TUI attaches to a shared background app-server unless an override like these is present (codex-rs/tui/src/daemon_startup.rs); that exclusion is what keeps this launch's provider, telemetry and headers in its own process.

- `args.extend_from_slice(passthrough);`: Explicit `-c` values after `--` come later and win.
- `(`: The OTLP SDK reads these at runtime; secrets never enter argv or files.
- `(`: The server folds delta points only. Codex 0.150+ hard-codes delta temporality in its metrics exporter, so this is a no-op there; it stays for older builds whose SDK read the standard preference.
- `"CODEX_ACCESS_TOKEN",`: Loaded as OpenAI auth at startup, over the network, even though this provider authenticates with TOKEVO_API_KEY.

### `provider_bounds_retries_and_turns_off_the_endless_reconnect`

- `assert_eq!(provider["supports_websockets"].as_bool(), Some(false));`: The WebSocket transport stays off and the headers survive.

### `known_window_sets_codex_context_and_compaction_before_passthrough`

- `assert!(args.ends_with(&pass));`: The user's own override comes last, so Codex applies it.

### `an_active_profile_model_is_overridden_by_the_launch_model`

- `let user = "[profiles.other]\nmodel = \"old\"\n";`: A profile chosen after `--` is followed too.
- `let (args, _, _) =`: Without a launch model nothing is overridden.

### `tool_environment_excludes_the_key_without_a_user_policy`

- `assert!(env.iter().any(|(k, _)| k == "TOKEVO_API_KEY"));`: The key is still in Codex's own environment, just not its tools'.

### `every_launch_carries_a_non_feature_override`

- `for model in ["", "vendor/model"] {`: Codex 0.157+ attaches the TUI to a shared background app-server unless a non-`features.*` override is present; ours must always be.

## codex_app.rs

### `render`

Render Codex's config.toml with the Tokevo provider and telemetry values. `prompt_capture` is the organization's Insights prompt-summaries decision the caller fetched from the server; it becomes `otel.log_user_prompt`.

### `render_for`

`render` plus the selected model's catalog context window, when the launch's `/v1/models` probe returned one. The app gets the same `model_context_window` / `model_auto_compact_token_limit` pair as the CLI launch; without a window both keys are left unset so a previous model's window never carries over.

- `let mut provider = DocumentMut::new();`: A separately named provider avoids altering other custom providers or auth.json.
- `for (key, retries) in super::codex::provider_retry_settings() {`: Same bounded retries as the CLI launch. The CLI's other half, `features.unbounded_connection_retries = false`, is global to Codex and would change the user's other providers too, so the app keeps Codex's endless reconnect on refused connections.
- `for key in super::codex::MEMORY_MODEL_KEYS {`: Memory extraction and consolidation otherwise ask this provider for OpenAI-only ids (`gpt-5.6-luna`, `gpt-5.6-terra`).
- `let overrides = super::codex::overrides(config, model, prompt_capture);`: App launches do not reliably inherit the terminal environment. OTLP headers live in the private user config, never argv or logs.
- `for exporter in ["exporter", "metrics_exporter"] {`: Spans stay off (trace_exporter = "none"); only the two live exporters carry credentials and identity.

### `OWNED`

Only these values are owned by the desktop adapter. Compare parsed values so native TOML formatting changes do not become conflicts. Keys added after a journal was written are absent from both its `applied` copy and the file that launch wrote, so older journals still match.

### `Preflight`

How closely `configure` inspects the settings it is about to manage.

- `Strict,`: Refuse to write over drift, so the caller can ask the user first.
- `Reconcile,`: The file was just rebuilt from its baseline; adopt what is on disk.

### `configure`

String-shaped `configure` with prompt capture off, for tests that only assert on the message or the routing values.

### `configure_checked`

Configure, keeping the distinction between drift the launcher can offer to repair and a failure that repairing would not fix.

### `reconcile`

Give Codex its baseline settings back and configure again, so the fresh journal records a true original. Everything Tokevo does not own — other providers, MCP servers, approval policy — survives.

### `configure_mode`

`launch` is the organization's prompt-capture decision and the selected model's catalog context window.

- `let (state_exists, state) = match preflight {`: A reconcile has just cleared the journal; read nothing back from it.
- `let write = if state_exists {`: Only back up the true baseline. Reconfiguration must not copy a managed config (including its exporter credentials) into another backup file.
- `return Err(ConfigError::Fatal(error));`: Rebuilding cannot make a failed write succeed.

### `force_restore`

Give every Tokevo-owned value back to its recorded baseline without asking whether the settings still look like the ones Tokevo wrote. `restore` refuses on drift by design; this runs only after the user accepts a repair.

- `let baseline = match state.get("original") {`: The journal holds the first settings Tokevo ever saw; its private backup says the same thing, and covers a journal that went missing.
- `Some(current) if parses(current) && baseline.as_deref().is_none_or(parses) => {`: Settings nothing can parse hold no unrelated edits worth merging.
- `let bare = toml_edit::de::from_str::<serde_json::Value>(&unrelated)`: Only Tokevo's own values were left, so there is nothing live to preserve; recover the whole baseline instead of an empty file.
- `if backup.is_some() && (backup == baseline || backup == target) {`: Drop the backup once the settings it protects are back; a backup saying something else is content nobody else holds, so it stays put.

### `restore`

- `let unrelated = restore_managed(current.as_deref().unwrap_or(""), None)?;`: Preserve the exact baseline when there are no unrelated edits, while retaining edits even after a successful reconfiguration journaled them. A reset file containing only Tokevo-owned values has no live preferences to preserve. Recover the original rather than emptying it.
- `let mut restoring = state.clone();`: Record the exact destination before writing it. A retry may accept that file, but never just an absence of managed keys.
- `let backup_path = backup_path(path);`: Accept an already restored config so cleanup can be retried after an I/O failure. Keep unknown backup edits and the journal for manual recovery.

### `installed_version`

The installed `OpenAI.Codex` package (Windows) or `com.openai.codex` bundle (macOS, now named ChatGPT.app), for the launch-time drift note.

### `launch`

- `eprintln!("Tokevo provider configured. New Codex tasks use it; fully quit and reopen Codex to apply telemet...`: New tasks re-read the provider and model; the telemetry exporter is built once at app start (codex-rs app-server `otel_reloader`).

### `native_preferences_survive_rotation_and_restore`

- `let mut doc = raw.parse::<DocumentMut>().unwrap();`: Native app edits, including a new unrelated OTEL setting.

### `app_provider_bounds_retries_without_touching_global_features`

- `assert_eq!(`: The feature is global: the user's own value stays as it was.

### `reconcile_tests`

Codex owns a handful of routing and telemetry values. When one of them drifts the launcher offers to rebuild them from the recorded baseline rather than leaving the user with an error and no way forward.

### `drifted_routing_is_rebuilt_while_unrelated_settings_survive`

- `assert!(configure(&path, &config, "m", Path::new(TOKEVO)).is_err());`: Someone repointed Codex; the launcher must ask, not decide.
- `assert_eq!(doc["model"].as_str(), Some("original"));`: The baseline model comes back; the edit made since it does not.

### `reconcile_recovers_a_missing_journal_without_losing_the_baseline`

- `assert!(configure(&path, &config, "m", Path::new(TOKEVO)).is_err());`: Managed settings with no journal: the backup still knows the baseline.

### `content_export_switches_stay_off_and_are_owned`

- `assert_eq!(doc["otel"]["log_user_prompt"].as_bool(), Some(true));`: Prompt capture is still the organization's decision.

### `a_journal_from_before_these_keys_still_matches`

- `let dir = tempfile::tempdir().unwrap();`: An older launcher wrote neither the window, the memory roles nor the content switches; its journal must not read as drift.

## config_files.rs

Strict reads and atomic writes for client configuration.

### `ConfigError`

Why a managed client configuration could not be written.

`Conflict` is drift the reconcile flow can clear by rebuilding the managed values from the recorded baseline; `Fatal` is an I/O failure that rebuilding cannot fix, so the launcher stops instead of offering a repair it knows would fail.

### `From`

Preflight refusals travel as plain strings through `?`; they describe reconcilable drift unless a call site marks them fatal.

### `remove_optional`

Remove a file that may already be gone.

### `jsonc_options`

JSON as editors and Node tools accept it in their settings files: comments and trailing commas, but no JSON5 extensions and no missing commas.

### `edited_object`

The text of a person's settings file after `edit`, with their comments, order and formatting kept. A missing or empty file starts as `{}`. A file that cannot be read or parsed is an error that names it, never an empty object: writing that back would erase the file.

### `set_property`

Set a property to `value`, touching the text only when it changes.

### `set_client_header`

Set the two Tokevo-owned request headers — the client label and this process's launch id — while preserving unrelated client headers. Header names are case-insensitive; an old spelling must not create duplicates.

### `write_with_backup`

Keep the original once, alongside the settings. Never replace an earlier backup.

A file that already holds exactly `content`, privately, is left alone: rewriting it would only bump its mtime and wake the agent's file watcher. A launcher keeps that true by writing nothing per-launch into a persistent file (see `telemetry::LAUNCH_ENV`); a file that still carries the launch id differs every launch and is rewritten as before.

### `is_private`

Whether the file already has the mode `write_private` would give it, so skipping an identical write never leaves a readable secret behind.

- `let _ = path;`: write_private sets no mode off Unix; an identical file is as good.

### `identical_content_with_a_readable_mode_is_rewritten_privately`

Cfg-gated: off Unix there is no mode to check, so the skip holds.

## cowork.rs

### `PROFILE_ID`

Claude Desktop validates appliedId as a UUID before opening a profile (`/^[a-f0-9-]{36}$/`, unchanged from 1.46388.4 through 2.19675.0). Keep the human-readable name separate from its on-disk identifier.

### `MANAGED_DEPLOYMENT_MODE`

The only key Tokevo sets in Claude's own preference files. Claude 2.x enters third-party mode because the applied profile sets `inferenceProvider`, and reads `deploymentMode` only from `Claude-3p/claude_desktop_config.json`, where only "1p" changes anything.

### `FIRST_PARTY_MODE`

The value Claude itself writes when the user switches back to Claude.ai.

### `CLIENT_NAME`

The `X-Client-Name` this launcher sends. It predates the command's rename to `claude-desktop`; the server's client identity, OTLP adapters and Insights key on this value, so it stays as is.

### `DESKTOP_HOME`

The `desktopHome` that enables chat, file analysis and Cowork.

### `SEALED_PREFIX`

Claude Desktop (4.x and later) replaces plaintext secrets in config library profiles with a DPAPI/Keychain-sealed value on every start, so the profile on disk stops matching the text Tokevo wrote within seconds.

### `Preflight`

How closely `configure` inspects the files it is about to manage.

- `Strict,`: Refuse to write when a managed document drifted, so the caller can ask the user before anything is overwritten.
- `Reconcile,`: The files were just rebuilt from their baseline; adopt what is on disk.

### `profile`

Build the Tokevo Cowork profile. `prompt_capture` is the organization's Insights prompt-summaries decision the caller fetched from the server: ON asks Cowork to include user prompts in its OTLP content capture, OFF exports no content at all. Tool details and assistant responses are never captured.

- `data.as_object_mut().unwrap().remove("inferenceModels");`: An explicit list overrides discovery even when discovery is enabled. Let the gateway catalog own model IDs and context capabilities.
- `let object = data.as_object_mut().unwrap();`: `desktopHome` replaces `chatTabEnabled` (deprecated in 5.x, no longer accepted from 2026-12-17); "standard" turns on chat, file analysis and Cowork. Earlier launchers wrote `chatTabEnabled: true`, which is that default, so it goes. A user's `chatTabEnabled: false` is kept as their choice and no `desktopHome` is added to contradict it.
- `for key in [`: Every other credential source the profile can name. The 2.x additions (helper args/Windows variant from 2.110/2.2553, IdP OIDC from 2.7032) are ignored under the static kind, but would come back into play if a user later changed it, carrying a stale helper or identity provider.
- `data["otlpTracesEnabled"] = json!(false);`: Cowork logs and metrics are what Insights folds; its spans carry nothing Insights reads, so trace export stays off in both branches.

### `set_tags_resource_attribute`

Claude Desktop drops an OTLP header whose value contains a comma ("value contains a comma; omitted from CLI exporter env", 2.9939–2.19675), so a multi-tag `X-Tokevo-Tag` never reaches Cowork's telemetry. The tags also ride as the `tokevo.tags=a;b` resource attribute, which the server reads the same way. Other resource attributes the user set are kept.

### `files_for_profile`

The journal records all four files. The last one, `<data root>/Claude/claude_desktop_config.json`, is what Claude 1.x read for `deploymentMode`; 2.x keeps its normal-mode data under `%APPDATA%\Claude` (or the MSIX-virtualized copy) and never reads this file, so writing it is inert there. It stays in the set so existing journals keep validating.

### `same_value`

Equal JSON, except that a string Claude Desktop sealed matches any string in the same place: sealing changes only how the value is stored, and each seal produces a different ciphertext.

### `desktop_matches`

Desktop preference files belong to Claude; Tokevo owns only deploymentMode. Keep the profile and selection metadata checks strict.

### `desktop_reapplyable`

Tokevo owns exactly one key in Claude's own preference files, so a file that does not claim a different deployment is simply ours to write again. Claude Desktop rewrites, resets and deletes this file on its own; treating that as an unresolvable conflict stranded users who had changed nothing. Claude 2.x also writes "1p" itself when the user switches back to Claude.ai sign-in; an explicit Tokevo launch is the user switching again.

### `claude_switched_to_first_party`

A desktop file Claude itself switched to Claude.ai ("1p"), keeping every other key it holds.

### `switched_to_first_party`

Whether Claude has switched itself back to Claude.ai since the last launch.

### `parsable`

Content no JSON tool can merge carries nothing worth preserving, so a reconcile falls back to the recorded baseline instead of failing.

### `is_tokevo_profile`

Only a document Tokevo plainly wrote may be deleted outright.

### `restore_desktop`

- `if object.keys().all(|key| key == "deploymentMode") {`: A reset desktop file can retain only our flag. There are no live user preferences to preserve in that case; recover the complete baseline.

### `configure`

String-shaped `configure` with prompt capture off, for tests that only assert on the message or the routing values.

### `configure_checked`

Configure, keeping the distinction between drift the launcher can offer to repair and a failure that repairing would not fix.

### `reconcile`

Rebuild the managed settings from the recorded baseline and configure again, so the fresh journal records a true original. Everything Tokevo does not own — MCP servers, other desktop profiles, unrelated preferences — survives.

### `configure_mode`

- `let (state_exists, previous) = match preflight {`: A reconcile has just cleared the journal; read nothing back from it.
- `restore(normal, third_party)?;`: Restore using the OLD filename before configuring the UUID profile. The existing journal validates all files/backups before any mutation.
- `Err(_) if preflight == Preflight::Reconcile => profile(json!({}), config, prompt_capture)?,`: A profile document we cannot read holds no settings worth keeping.
- `docs[1].as_object_mut().unwrap().remove("hybridPointer");`: A bootstrap pointer wins over appliedId in the desktop loader.
- `config_files::write_private(`: Journal before the first write so a crash/partial rollback remains recoverable.

### `restore`

- `if !(already`: A desktop file Claude switched to "1p" itself keeps the user's other preferences; restore puts the recorded baseline mode back on it. Any other replacement keeps the journal and backups for recovery.
- `let mut restoring = state.clone();`: Journal exact targets before any file write so interrupted cleanup can resume without accepting a missing or unrelated replacement document.

### `strip_profile_entries`

Hand the profile library back to its baseline while keeping profiles the user added alongside ours. `None` means the document held nothing but Tokevo's own bookkeeping and should go away entirely.

- `for key in ["appliedId", "hybridPointer"] {`: Profile selection is Tokevo's to give back, not to guess at.

### `force_restore`

Return every managed file to its recorded baseline without asking whether the current contents still look like the ones Tokevo wrote. `restore` refuses on drift by design; this runs only after the user accepts a repair.

- `let baseline = match state["files"]`: The journal holds the first content Tokevo ever saw; its private backup says the same thing, and covers a journal that went missing.
- `if backup.is_some() && (backup == baseline || backup == target) {`: Drop the backup once the file it protects is back; a backup saying something else is content nobody else holds, so it stays put.
- `for id in [PROFILE_ID, LEGACY_PROFILE_ID] {`: A journal written under the other profile id leaves its document behind.

### `installed_version`

The installed Claude Desktop: the `Claude` MSIX package on Windows, the `com.anthropic.claudefordesktop` bundle on macOS.

### `launch`

- `ConfigError::Fatal(message) => super::exit_with(&message),`: Rebuilding cannot undo a write that already failed.

## deepseek.rs

### `PROFILE`

The profile `tokevo launch` boots (`dsh web`).

### `dsh_home`

Harness's home: `DSH_HOME`, else `~/.dsh`.

### `web_port`

The port `dsh web` listens on: the client's own `--port`, else upstream's default.

### `is_ssh_session`

Whether this terminal is an SSH session, where the Web UI's 127.0.0.1 address is on the remote machine and no browser opens.

### `web_notice`

What to print before `dsh web` starts. Harness has no terminal UI: it serves a Web UI and keeps running, so without this the launch looks like it hangs after the `dsh web: <url>` line, especially over SSH.

### `user_config`

One Harness entry's config as the member's own layers leave it, below the launch overlay: the home patch over the `web` profile patch.

Harness 0.1.7 replaced `settings.yaml` with these id-keyed patch lists and stopped reading the document a `settings` entry points at, and a later patch replaces an entry's config wholesale. So the overlay restates what it keeps; a patch that only set the Tokevo fields would drop the member's other providers for the run. The bundle layer below the member's sets no `llm-pi-ai` config and only `provider` / `model` for `agent-default-model`, both of which the overlay sets itself, so nothing built in is lost.

- `if has_tag(value) || names_expression(&raw, id) {`: A `!!js` expression has no JSON form to merge into.

### `names_expression`

serde_yaml drops `!!` tags and keeps the expression's source as a plain string, so look for one in the raw text of the top-level item whose own `id:` is the entry. Items start at the indentation of the document's first `-`; an item's own keys sit at its key column, the column of the text after its `- ` (or of its first key line when the dash stands alone), so an `id:` nested deeper, another entry that merely mentions this one, or a comment does not count. A flow-style document has no block items and is read as one.

### `prepare`

- `let legacy = home.join("settings.yaml");`: Harness imports a leftover `settings.yaml` into the profile on its next start, renaming the file first, and refuses writes to the entries this overlay pins, so a launch would leave those two sections only in `settings.yaml.imported`. Let Harness import it on a plain run first.
- `provider["displayName"] = json!("Tokevo");`: Keep configured reasoning, compatibility, retry and model capabilities; only routing/authentication and the selected catalog metadata are managed.
- `let patch_file = temp.path().join("patch.yaml");`: Launch-time overlay entries, applied after every home and profile layer; Harness refuses Settings edits to an entry an overlay pins, so the per-launch header never reaches the member's own profile.

### `overlay_config`

The config the launch overlay gives one Harness entry.

### `overlay_restates_the_members_layers_and_never_serializes_tokevo_secret`

- `let original = "- id: llm-pi-ai\n  config: {providers: {stale: {api: openai-completions}}}\n- id: agent-def...`: The profile's own entries, an older llm-pi-ai config the home patch replaces, and a `!!js` expression on an entry the launch leaves alone.
- `for expression in [`: A managed entry holding an expression cannot be merged; serde_yaml would hand back its source as a plain string.

### `expression_check_reads_only_the_managed_entry`

- `for raw in [`: An expression elsewhere is not the managed entry's: another entry that mentions it, an id that merely starts with it, a nested `id:`, or an indented sequence must not refuse the launch.

### `refuses_a_settings_yaml_harness_has_not_imported`

- `let home = tempfile::tempdir().unwrap();`: Harness would import it during the launch, rename it, and refuse the writes for the two pinned entries, stranding them in the renamed file.

### `empty_yaml_documents_match_the_harness_loaders`

- `for raw in [`: The template Harness writes for a new profile, and an entry without config.

## desktop.rs

Native desktop startup metadata and shared telemetry environment cleanup.

### `startup`

- `"windows" => Ok(("powershell.exe".into(), vec!["-NoProfile".into(), "-NonInteractive".into(), "-Command".in...`: Values interpolated here are fixed enum metadata, never user input. The OpenAI.Codex package is displayed as ChatGPT in newer releases. Match its installed package identity as well as the legacy app name.

## droid.rs

### `merge`

- `if models.iter().enumerate().any(|(other, entry)| {`: Droid derives IDs from display name and its occurrence count. Reserve one unambiguous label rather than guessing which invalid/legacy entries the native loader will filter before counting duplicate names.
- `for field in [`: A previous authentication helper or cloud provider must not supersede this key.
- `settings["model"] = json!(id);`: Current documented default plus the older session-default shape used by existing clients. Invocation also passes --model to avoid default drift.

### `prepare`

- `let offset = usize::from(args.first().is_some_and(|arg| arg == "exec"));`: Droid dispatches subcommands before parsing their options. Leading --model hides `exec`/--version from that dispatch and opens the TUI.
- `let native_command = args.first().is_some_and(|arg| {`: Recheck this list against native help on every Droid upgrade. A first positional argument may also be an interactive prompt, so it cannot safely be classified as a subcommand merely because it is not `exec`.

### `cleanup_credentials`

Some Droid versions persist the expanded environment key during startup. Restore only this invocation's exact credential on our marked entry, leaving native normalization and unrelated/user-edited fields intact.

### `native_normalization_does_not_duplicate_the_managed_model_or_keep_expanded_key`

- `cleanup_credentials(&path, "another-key").unwrap();`: A concurrent credential edit is not overwritten.

## external.rs

Client-owned execution with Tokevo-owned inference configuration.

### `SUPPORTED`

Tools launched through this module, in the order `tokevo launch` lists them.

### `PreparedLaunch`

- `pub temporary: Vec<tempfile::TempDir>,`: Retain private client settings until the child exits (including spawn failure).

### `prepare`

Build the child process plan for a client-owned launch. `prompt_capture` is the organization's Insights prompt-summaries decision the caller fetched from the server; only Copilot reads it here (its GenAI content switch), the desktop apps take it through their own `launch`.

- `plan.set(`: GenAI semconv content capture puts the prompt text on the gen_ai events; on only when the organization asked for prompt summaries.

### `launch`

- `super::jan::launch(config, model, args, prompt_capture);`: Env and argv only: nothing is written, so there is nothing to hold until the child exits.
- `let command = if tool == "oh-my-pi" {`: Install before creating private configuration: installer exits skip Drop.

### `copilot_telemetry_is_authenticated_and_missing_identity_disables_export`

- `assert!(!plan`: Without an identity nothing exports, so there is nothing to capture into.

## jan.rs

Jan Agent (`tokevo launch jan-agent`; the binary is `jan`, janhq/jan) on the Tokevo router. The launch name is not bare `jan` because the Jan desktop app is also Jan, and ships a `jan` CLI of its own (`serve`, `launch`, `models`) that prints the same `jan <ver>` version line: the binary is told apart by `jan cli agent`, which only Jan Agent has.

Managed mode only. Jan takes a gateway at run time the way Claude Code does, so the launch is argv and environment and nothing else: `--provider tokevo --model tokevo/<id>`, `TOKEVO_API_KEY` (Jan reads it as `<PROVIDER>_API_KEY` for the named provider), `JAN_BASE_URL` and `JAN_CUSTOM_HEADERS` (the attribution headers, Claude's `ANTHROPIC_CUSTOM_HEADERS` format). Jan keeps a provider configured this way session-scoped: it never writes it to `~/.jan`, and refuses to change the Tokevo sign-in while the key comes from here, so the user's own Jan configuration is untouched and there is nothing to restore.

What a build supports is read from `jan cli agent status`, never guessed from its version: the launch runs only when that report shows the run-time overrides and resolves the `tokevo` provider to this band with the key and both headers, and metrics are exported only when it reports `otlp-delta` (delta points that each carry `session.id`).

### `CLIENT`

The client label Insights stores Jan Agent under; also Jan's own `service.name` and the product token of its `Jan-Agent/<ver>` User-Agent.

### `PROVIDER`

Jan's built-in provider id for Tokevo.

### `REQUIRED_CAPABILITIES`

Capabilities a build must report for a managed launch.

### `METRICS_CAPABILITY`

Metric points that are delta and each carry `session.id`: what Insights can fold. Without it a launch exports logs only.

### `INSTALL_SH`

The official installers: the latest agent-nightly build, into `$JAN_INSTALL_DIR` or the per-user directory `install_locations` checks.

### `JAN_OTEL_KEYS`

The telemetry keys this launcher owns beyond the shared exporter block.

### `INFERENCE_UNSET`

The inference keys this launcher owns. `JAN_API_KEY` beats `TOKEVO_API_KEY`; `TOKEVO_BASE_URL` is the Tokevo CLI's own form (no `/v1`); `TOKEVO_WEB_URL` would steer Jan's sign-in pages.

### `Mode`

Where the launch flags go.

- `Tui,`: Bare `jan`: the interactive TUI. Flags go first.
- `Headless { insert_at: usize },`: `jan cli agent run|step …`: flags go right after `run`/`step`, the position clap accepts them in (the TUI's top-level flags are not global).

### `Invocation`

A classified passthrough: the arguments to hand Jan (a lone task word already turned into `--task`), where the launch flags go, and the project the agent will run in (for the pre-launch probe).

### `TOP_VALUE_FLAGS`

Top-level TUI flags that take a value (`--resume` takes one optionally).

### `OWNED_FLAGS`

Flags the launch sets itself; a second copy would be a clap error or would route the session away from Tokevo.

### `NATIVE_SUBCOMMANDS`

Native subcommands `tokevo launch jan-agent` does not start: they are not agent sessions, or (RPC) take their provider from their host.

### `classify`

Classify what follows `tokevo launch jan-agent`. Pure: no process, no I/O.

- `if let Some(flag) = args.iter().find_map(|a| owned_flag(a)) {`: Only agent sessions get here: a native subcommand was already refused with its own message, whatever flags it carried.

### `classify_mode`

- `i += match args.get(i + 1) {`: `--resume [ID]`: clap takes the next word as the id when it is not a flag, so the classifier does too.
- `let task = args.remove(*only);`: Jan's TUI takes no positional prompt; a lone word is the task.

### `child_args`

The child's argv: the launch flags in the position the mode takes them. The catalog id always gets the `tokevo/` prefix, even when it already starts with one (`tokevo/auto`): Jan strips exactly one provider prefix.

### `band_base_url`

The band's OpenAI-compatible root, as Jan's providers spell it.

### `inference_env`

What inference needs: the key, the band and the attribution headers. The user's own `JAN_CUSTOM_HEADERS` lines are kept, the two Tokevo owns are replaced (any case).

### `telemetry_env`

The telemetry block. Logs always when there is an identity to send them under; metrics only when the build folds (`otlp-delta`); traces never: Insights counts spans and log events alike, so both would count every request and tool call twice.

- `env.push(("JAN_AGENT_ENABLE_TELEMETRY".into(), "0".into()));`: No identity: say so explicitly, so a `[telemetry] enabled = true` in the user's Jan config cannot export to a stale endpoint.
- `env.push(("OTEL_LOGS_EXPORT_INTERVAL".into(), "15000".into()));`: The launcher's heartbeat: Insights calls a session live while it reports within five minutes.

### `probe_env`

The probe's environment: exactly the inference environment, with Jan's update check and telemetry off. Telemetry is decided after the probe, from what it reports; `status` never starts OTLP anyway.

### `child_env`

Inference and telemetry merged for the child: later sets win, and nothing that is set is also unset.

### `ProbeFailure`

Why a probe refused the launch, each with its own remedy.

- `Outdated {`: The build predates the run-time overrides.
- `NoProvider,`: No `tokevo` provider resolved.
- `Redirected {`: The provider resolved somewhere else, or from somewhere that is not this launch (a project `[provider]` override, say).

### `Capabilities`

What a passing probe tells the launch.

- `pub metrics: bool,`: The build exports delta metrics with `session.id` on every point.

### `check_status`

Read `jan cli agent status --provider tokevo` output. Pure.

### `install_locations`

Where the official installers put `jan` when it is not on PATH: they only add themselves to PATH on request (`install-jan-agent.ps1 -AddToPath`), or warn (`install-jan-agent.sh`).

### `parse_version`

`jan --version` prints `jan <ver>`: nightlies `X.Y.Z-N`, other builds `X.Y.Z`. Anything else is some other program named `jan`.

### `AGENT_HELP`

Only Jan Agent has this subcommand; the Jan desktop app's `jan` answers `--version` just the same. Help exits before Jan reads any configuration.

### `DESKTOP_EXE`

The Jan desktop app's executable. The app installs to `%LOCALAPPDATA%\Programs\Jan`, the Jan Agent installer's default for `jan.exe` too: the names differ only in case, so on a case-insensitive file system the agent's path finds the app, and `Jan.exe --version` opens it.

### `has_entry_named`

Whether `dir` holds an entry spelled exactly `name`, case included.

### `is_file_named_exactly`

A file that is spelled on disk exactly as `path` spells it.

### `path_entries`

`exe` in each absolute PATH directory. Pure. An empty entry would give a bare `jan`, which `is_file` looks for in the current directory while `Command::new` searches PATH, so the checked file would not be the one run; a relative entry depends on the current directory.

### `candidates`

Every `jan` to try, in order: each PATH directory, then the installers' directories, each once. Every PATH match counts, not the first: the Jan desktop app puts its own `jan` on PATH, ahead of wherever Jan Agent is. Only the native binary counts: Jan Agent ships as `jan`/`jan.exe` alone, with no `.cmd` or npm shim.

### `desktop_app_dir`

The Jan desktop app's folder, when the app sits where the Jan Agent installer would put `jan.exe` (Windows).

### `failure_detail`

The stderr line worth showing from a failed `jan cli agent status`, and whether clap wrote it. Clap's `error: …` line comes first and its last line is only "For more information, try '--help'."; it means this build does not know the probe's arguments. Jan's own failures print `Error: …`.

### `Run`

A finished child's output, or why there is none.

### `run_captured`

Run `command args` with piped output, killing it after `timeout`.

- `let drain = |pipe: Option<Box<dyn Read + Send>>| {`: Drain both pipes on their own threads so a chatty child cannot block on a full pipe while we wait for it.

### `locate`

The `jan` to launch: every PATH match first, then the installers' directories, each checked to be Jan Agent. When none is, Jan Agent is installed with the official installer, the way the npm agents are (`process::ensure_agent_installed`), and looked for again; exits with the install hint when that is not possible or does not produce one.

- `let desktop_in_the_way = windows && desktop_app_dir(&env).is_some();`: The installer's default folder there is the Jan app's own: installing would replace the app's Jan.exe, so that case stays a manual step.

### `install`

Run the official installer for this platform with the terminal attached, so its progress shows. True when it reports success.

- `let mut command = Command::new("bash");`: From a file, not `curl | bash`: piped, the script has no BASH_SOURCE and prints an unbound-variable error under set -u.

### `find`

The first candidate that is Jan Agent, or why each one was not.

### `Refusal`

Why the probe refused, and how the launch ends on it: exit 2 for a build or a configuration the user has to change, 1 for a probe that could not run. `updatable` marks the refusals a newer Jan build answers.

### `ProbeFailure::updatable`

A build that predates the run-time overrides, or resolves them only in part; not a project override or output it cannot read.

### `probe`

Run the probe and decide.

- `let (detail, usage) = failure_detail(&stderr);`: Jan's own message (a bad agent.toml, a missing --project directory), or clap's for a build that does not know the probe; the status JSON itself is never echoed, since it can carry hook commands.

### `probe_or_update`

Probe, and when only a newer Jan build would pass, run `jan update` once and probe again. Exits on a refusal that remains.

- `log_info(`: The refusal's own text asks for `jan update`; it is shown only if the update does not get the build past the probe.
- `_ => refusal.exit(),`: A failed update leaves the old build: its refusal stands.

### `launch`

Launch Jan Agent on the Tokevo router. Never returns.

### `only_a_build_that_is_too_old_gets_jan_update`

- `let redirected = ProbeFailure::Redirected {`: A project override is the user's to remove, and output that does not parse says nothing about the build's age.

### `value_flags_are_skipped_when_finding_the_subcommand`

- `let inv = classify(&s(&["--task", "cli", "--image", "a.png"])).unwrap();`: `--task cli` is a task, not the `cli` subcommand.

### `the_desktop_apps_jan_exe_is_never_a_candidate`

- `let desktop = tempfile::tempdir().unwrap();`: On Windows `is_file` finds `Jan.exe` under the agent's `jan.exe`.

### `a_rejected_probe_shows_the_clap_error_line_not_the_help_footer`

- `let clap = "error: unrecognized subcommand 'cli'\n\nUsage: jan.exe <COMMAND>\n\n\`: The Jan desktop app's `jan`, asked for `jan cli agent status`.

## mod.rs

Port of commands/launch.ts — the launch command. main.rs pre-dispatches `tokevo launch …` straight here (bypassing clap), the same way the TS bypassed commander via allowUnknownOption + passThroughOptions.

Launch API access check / inline re-auth

launchClaudeTool with a DI seam for tests

The launch command entry (main.rs pre-dispatch)

### `MODELS_PROBE_TIMEOUT`

Deadline for the launch's `GET /v1/models` (and its prefetch, which must use the same value: the first caller's timeout governs a shared read).

### `AUTH_ME_TIMEOUT`

Deadline for the identity read `GET /auth/me` a launch makes when no user id is saved. It only decides whether client telemetry can be exported, so a slow server costs at most this long instead of the transport default.

### `ensure_api_access_for_launch`

Probe the Tokevo API with the saved key (GET /v1/models). When the key is rejected (401/403), offer an inline browser re-auth (TTY only) and retry once. This never exits: a declined or failed re-auth degrades to a warning and the launch continues with the saved key — requests may still fail until the user runs `tokevo auth`.

- `let mut to_save = saved_config_for_update().unwrap_or_else(|| refreshed.clone());`: Persist onto the saved file rather than onto the config in hand: under the TOKEVO_API_KEY/TOKEVO_BASE_URL bypass the latter is env-synthesized, and writing it back would drop the real model preferences and metadata. With nothing saved yet, this re-auth is a first login and legitimately creates the file.
- `log_warning(&format!("Could not persist refreshed credentials: {err}"));`: The refreshed key still works for this launch; warn so the user knows the next run will need another re-auth.

### `apply_credentials`

Apply freshly acquired credentials onto a config.

The key metadata must describe the NEW key: carrying the dead key's id or expiry forward would make logout revoke the wrong key and expiry warnings fire on a valid one. Unknown (legacy server) stays unknown.

### `ClaudeLaunchDeps`

- `pub fetch_prompt_capture_enabled: Box<dyn Fn(&TokevoConfig) -> bool + 'a>,`: Whether the active organization opted into Insights prompt summaries; decides OTEL_LOG_USER_PROMPTS for this launch. Best effort, OFF on error.
- `pub saved_config_for_update: Box<dyn Fn() -> Option<TokevoConfig> + 'a>,`: Merge target for background writes; `None` when nothing is saved yet.

### `FirstUsePick`

What a launch does about a missing default model (see the first-use pick).

- `NotNeeded,`: A default is saved, or this agent does not need one.
- `Ask,`: Ask now and save the answer.
- `NoTerminal,`: No terminal to ask: launch without a default.
- `NoCatalog,`: The catalog could not be read: launch without a default.

### `first_use_pick_decision`

The first-use pick is an offer, never a gate: only a readable catalog and a terminal to answer it lead to a prompt; otherwise the launch goes ahead.

### `BUILTIN_TOOLS`

Agents launched by this module's own match arms; `external::SUPPORTED` holds the rest.

### `tool_names`

Every tool `tokevo launch` accepts, in the order help and errors list them.

### `RENAMED_TOOLS`

Tools that were renamed, as (former name, current name). The former name keeps working with a note, so scripts and docs written for it still run.

### `canonical_tool`

The current name for a tool word, and the former name when it was one.

### `unknown_tool_message`

The tool positional is always an agent name. A model is chosen only with --model, so any other word is refused before auth or installs; the one thing it gets first is an update check, since a newer CLI may know it.

### `reviewed_client`

The client release a launcher was reviewed against, for `--check`.

### `needs_catalog_model`

Agents that need a catalog model: the saved default when no --model is given. Claude Code and Claude Desktop pick from the catalog themselves. Codex CLI is included: with no model it falls back to its own built-in default (`gpt-6.1-sol` since 0.159.1), an OpenAI id outside the catalog.

### `saved_default_in_catalog`

Whether a saved default model is still in the catalog. A trailing context suffix (`[1m]`) is ignored on both sides: the router serves a catalog `…[1m]` id without it too, so neither form is stale.

### `codex_session_pick`

Like Claude Code, an interactive Codex launch lists the catalog for each session, the saved default preselected, unless a model was already chosen with `--model` or after `--`. A session pick is not saved.

### `StaleDefault`

What a launch does about a saved default model the catalog no longer lists (see `stale_default_decision`).

- `NotStale,`: Listed, not sent, or no readable catalog to check against.
- `Ask,`: Offer the pick and save the answer.
- `Warn,`: No terminal to choose another: launch with it anyway and say so.
- `Refuse,`: No terminal, and Codex would request it: every request would fail.

### `stale_default_decision`

A saved default the catalog no longer lists (retired, or another band's or organization's) would reach the agent unchecked and fail on its first request with the router's "model not found". It only matters when it is sent: not after `--model`, and for Codex not when a model follows `--`, which Codex requests instead (`codex_model_problem` checks that one).

### `codex_model_problem`

Check the model Codex will actually request, including one it would take from its own `config.toml` or active profile, against a readable catalog. A model the user names after `--` only warns, as `--model` does; one inherited from Codex's settings refuses, since every request would answer "model not found". The launch's own model was checked before the pick.

### `save_default_model`

Save a first-use pick as the default model: on the saved config (never the env-synthesised one, which must not overwrite the credentials on disk) and on this launch's config. A save failure only costs asking again next time.

- `if crate::config::config_exists() {`: The TOKEVO_API_KEY/TOKEVO_BASE_URL bypass has no config file; the pick then applies to this launch only.

### `resolve_claude_launch_mode`

The Tokevo router is the default. `--native` (Claude only) uses the local install's own auth and never touches the Tokevo API.

### `claude_session_args`

Reset saved user/project/resumed model selections for ordinary router runs. `default` is Claude Code's reset sentinel, not a pinned catalog model. An explicit per-run Claude --model after Tokevo's `--` remains authoritative.

### `launch_claude_tool`

- `log_step_quiet("Pin Claude Code version", StepStatus::Active);`: Pin Claude Code to a single Tokevo-vetted version. Resolve the target (override → server manifest → baked-in constant), then hard-reconcile the global install to it (unless --no-pin-claude / TOKEVO_SKIP_CLAUDE_PIN). The command entry handles --check before reaching this launch path. Config is best-effort here — native launches may be unauthenticated, in which case the constant fallback is used.
- `if !skip_pin {`: Disable Claude Code's background auto-updater for the whole pin+launch flow. The version probe, the reconcile install, and the spawned session all inherit this from the process env, so the updater can't fire on a `claude` invocation and race our pin. (DISABLE_AUTOUPDATER still allows our reconcile to install a specific version; DISABLE_UPDATES would block that, so it's set only on the launched session below.)
- `let pin_enforcement_env: IndexMap<String, String> = if skip_pin {`: Freeze Claude Code's self-update while the pin is enforced. Without this, Claude Code updates the just-reconciled binary in place to `latest` on launch, so the session runs a newer-than-pinned version.

  - DISABLE_AUTOUPDATER stops the background update check.
  - DISABLE_UPDATES additionally blocks `claude update`/`install`.

  \--no-pin-claude / TOKEVO_SKIP_CLAUDE_PIN restores stock auto-updating.
- `let pin_line = format!(`: Only a pin that changed something (installed or reinstalled Claude Code) is worth a line; "already pinned" is bookkeeping.
- `if let Some(model) = &opts.model {`: A per-launch model override may name a model the config has never seen, so its context window (auto-compact) is unknown. Fetch metadata once and cache it; on failure the launch continues with auto-compact percentage only.

  The test is "does the cache hold a window", not "does the cache hold a row": a catalog row with a NULL `context_length` caches as `{supports_tools}` alone, and an older CLI wrote exactly that for every Anthropic id on stag. Treating that row as an answer skipped the `/v1/models` fallback forever and pinned the 200k built-in over the 1M the listing publishes.

  Deliberately the stored row only, not `get_claude_context_window`: that helper falls through to the built-in default, which covers every Anthropic id, so a never-cached `--model anthropic/...` would resolve to 200k here with no request and the listing's 1M would never be asked for. The built-in is a floor for when the deployment describes nothing (see `DEFAULT_ANTHROPIC_CONTEXT_WINDOW`), and the hydrate itself persists it when the fetch fails, so an unreachable server costs one 2.5 s attempt, never a lost launch. The fetch happens once per model per config.
- `if let Some(mut persisted) = (deps.saved_config_for_update)() {`: Persist only the metadata — per-launch tier overrides must not leak into the saved config — and merge it into the saved file rather than into `base_config`, which under the TOKEVO_API_KEY/TOKEVO_BASE_URL bypass is env-synthesized: writing that back would drop the real key_id (leaving logout with nothing to revoke), the expiry and the model preferences. Nothing saved means nothing to cache into.
- `let prompt_capture = mode != ClaudeMode::Native`: Prompt text leaves the machine only when the organization asked for summaries; the answer comes from the server, never from local config.

### `resolves_identity`

Agents whose launch calls [`ensure_telemetry_identity`].

### `probed_agent`

The npm-installed client a launch probes with `<bin> --version` before starting it.

### `cache_resolved_user_id`

- `let Ok(_lock) = crate::organizations::lock() else {`: Identity belongs to the effective credential and server used by /auth/me. Re-read disk after the request: an environment override or intervening sign-in must never associate that identity with different saved credentials. A sign-in under way will replace the file; the id is found again later.

### `prompt_capture_for`

The organization's Insights prompt-summaries decision for a non-Claude launch. Asked of the server only when this launch exports telemetry at all (a resolved user identity); any failure reads as OFF, so prompt text never leaves the machine on a guess. Prints the same notice Claude Code shows.

### `auto_repair_enabled`

Escape hatch for automation, which has no terminal to answer a prompt at but still needs the launch to get past a repairable conflict.

### `Repair`

A client-configuration conflict the launcher knows how to repair.

Managed settings drift for reasons the user never chose — the desktop app rewrites its own preferences, a file is reset, a journal goes missing — so the launcher offers the repair and continues instead of dead-ending on an error the user cannot act on.

- `detail: &'a str,`: What drifted, in the launcher's own words.
- `done: &'a str,`: Printed once the repair succeeded.
- `remedy: &'a str,`: What to run when nobody is at the terminal to answer.

### `Repair::resolve`

Ask, repair and return so the caller can carry on; or exit having touched nothing. Never returns without the conflict resolved.

### `resolve_model_reference`

Resolve a model reference against the probed catalog: exact id, unique short form, or family prefix; several family hits → interactive pick. strict (Codex App's explicit or saved model): unknown names exit with the catalog listed. lenient (--model for every other agent): unknown names warn and pass through verbatim so router-served models outside the catalog keep working.

- `println!("  {}", crate::ui::style::bold("Models:"));`: One model per line: a comma-run of ids is unscannable and the whole point of this error is picking the right one to retype.

### `prefetch_launch_reads`

Start the launch's independent reads on background threads before the self-update check and the access probe, so they overlap instead of running one after another: the access probe's `GET /v1/models`, the version-pin manifest (Claude Code only), the organization's features (every launch with a config reads them for the capture notice), the identity read `GET /auth/me` (agents that export telemetry and have no saved user id) and the npm client's `--version` probe. Each later read of the same URL joins its prefetch (`http::shared_get`), the install check joins the probe, and the native-routing probe and model metadata fallback reuse the access probe's listing. Nothing here decides anything: a prefetch that fails is read as the same failure by its real caller, with the same fallback as before. A launch the update check relaunches discards them.

### `run`

Entry point for `tokevo launch …`. `raw_args` excludes the leading "launch". Never returns.

- `let mut full_args = vec!["launch".to_string()];`: Transparent pre-launch self-update (6h cooldown). A direct install ends in relaunch_updated_binary, which is `-> !` and exits this process, so if this call returns at all the old binary is still the right one to carry on with.
- `if tool.is_none()`: Help before the tool positional renders the launch help (after it, -h passes through to the agent, matching passThroughOptions).
- `auto_update_for_unknown_launch(&full_args);`: An agent added in a later release is unknown here: update first (relaunching onto the new binary, which decides), so an old CLI is not stuck refusing it until someone runs `tokevo update`.
- `if tool.as_deref().is_some_and(|t| t != "claude")`: Validate client-specific flags before diagnostics or launch side effects.
- `let loaded_config = timing::phase("config load", load_tokevo_config);`: Tags and the capture choice apply to every agent. Resolve them once, before any header is built, so every launcher reads the same answer.

  The env-aware config is read here, once, for the whole launch: tags, offline inspection, the update check's endpoint and the access probe all use this copy. Writes later in the launch (re-auth, identity cache, default model) re-read the saved file themselves, as before.
- `if tool.as_deref() == Some("jan-agent") {`: Jan's arguments are classified before any side effect: a native subcommand the launcher does not start, or a flag it sets itself, fails before auth, install or update.
- `if launch_opts.check {`: Offline inspection must precede updates, auth probes, installers and writes.
- `if let Some(agent_type) = &launch_opts.agent_type {`: An unknown tool word was already refused above, --check or not.
- `let api_config = loaded_config.as_ref().ok().filter(|_| !native_claude);`: Native Claude auth never touches the Tokevo API.
- `if let Some(config) = api_config {`: Start the launch's independent reads before the update check, so a check outside its cooldown overlaps them instead of preceding them.
- `let mut models_probe: Option<ModelsProbeResult> = None;`: Pre-launch API-key health check (skipped for native Claude auth, which doesn't touch the Tokevo API). A rejected key triggers an inline re-auth offer; failures degrade to warnings — the launch is never blocked on this probe. The model catalog it returns also resolves --model values below.
- `log_info(&format!("  Tags:      {}", attribution.tags_label()));`: Claude prints its tags in the preflight matrix.
- `let features = timing::phase("org features", || {`: Capture is never silent: the organization's switch comes from the server, a failure reads as off and never blocks the launch.
- `let default_model = probed_config`: Not authenticated yet — each tool branch surfaces its own error.
- `let wants_first_use_pick = launch_opts.model.is_none()`: `tokevo auth` does not choose a default model. An agent that needs a catalog model and has none saved asks once, here, and the pick becomes the saved default. Claude Code picks for itself and is not affected.

  The pick is an offer, never a gate: without a terminal to answer it, or when the catalog could not be read (the probe never blocks a launch), the launch goes ahead with no default, as it did before the pick existed, and says how to choose one.
- `if launch_opts.model_picker && launch_opts.model.is_none() {`: Bare `--model`: pick a model from the catalog interactively.
- `if let Some(model) = launch_opts.model.clone() {`: Codex App resolves both explicit and saved models strictly below.
- `let Some(tool) = tool else {`: No tool argument: `tokevo launch --model [id]` (and friends) launch Claude Code on the Tokevo router.
- `let (command, probed) = timing::phase("client install check", || {`: One `codex --version` answers both whether Codex is installed and which version it is (started early by the prefetch).
- `let context_window = models_probe`: The launch probe already listed the catalog; no extra request.
- `let tokevo_base_url =`: Tokevo /v1/ uses the openai-responses format.
- `let mut env_pairs = vec![`: OpenCode reads the standard OTEL_\* environment once experimental.openTelemetry is on (set in the config above). Every OTEL_\* key the launcher owns is cleared first so a stale shell endpoint cannot receive the client's telemetry.
- `let prompt_capture = matches!(`: Only Copilot, Codex App, Cowork and Jan can put prompt text on their telemetry; Droid, DeepSeek Harness and OMP have no such switch, so the server is not asked on their behalf.
- `let context_window = models_probe`: Same catalog window as the CLI launch; the probe is already in hand.
- `other => exit_with(&unknown_tool_message(other)),`: Unknown words were refused before any side effect; this arm only keeps the match exhaustive.

### `desktop_model_resolution_uses_the_catalog_id`

- `for input in ["example-model", "openai/example-model"] {`: Saved defaults and explicit selections use the same canonicalizer.

### `claude_model_flag_still_resolves_ids_short_forms_and_family_prefixes`

- `let model = |id: &str| crate::claude::runtime::ModelInfo {`: `tokevo launch claude --model <x>` goes through the lenient path.

### `the_tool_list_has_one_source_and_excludes_models_and_retired_agents`

- `for word in [`: Model names and retired agents are not tools, and neither is bare `jan`: it would also name the Jan desktop app.

### `identity_cache_requires_the_same_saved_credential_and_endpoint`

- `let replacement = TokevoConfig {`: A later sign-in must not receive the result of an older auth request.

### `a_saved_default_is_checked_against_the_catalog_up_to_its_context_suffix`

- `assert!(saved_default_in_catalog(`: The router serves the catalog's `[1m]` id without the suffix.
- `assert!(!saved_default_in_catalog(`: A retired model is not swapped for a neighbour that shares a prefix.

### `a_stale_saved_default_is_checked_only_when_the_agent_sends_it`

- `assert_eq!(`: Without a terminal, Codex refuses; the other agents warn and launch.
- `for (saved, given) in [("vendor/live[1m]", false), ("", false), ("retired", true)] {`: A listed default (context suffix ignored), none, or `--model`.
- `assert_eq!(`: Claude Code picks for itself.
- `for pass in [`: Codex requests a model named after `--` instead of the default.
- `let none: Vec<String> = Vec::new();`: No readable catalog: nothing to check against.

### `codex_refuses_a_retired_model_inherited_from_its_own_settings`

- `assert_eq!(check("vendor/live", &[], stale), None);`: The launch model replaces Codex's own setting.
- `let profile = "profile = \"a.b\"\n[profiles.\"a.b\"]\nmodel = \"tokevo-1-preview\"\n";`: A profile the launch cannot address keeps its stale model.
- `assert!(matches!(`: A model named after `--` is the user's choice: warn only.
- `let pass: Vec<String> = Vec::new();`: No readable catalog: nothing to check against.

### `native_never_falls_through_into_tokevo_mode`

- `assert_eq!(*spy.loads.borrow(), 0);`: Native must never build the Tokevo plan or load config for it.

### `real_runtime_only_pins_models_for_explicit_catalog_launches`

- `let passthrough = vec!["--model".to_string(), "sonnet".to_string()];`: Explicit Claude arguments after `--` remain Claude's own choice.

### `rehydrates_a_cached_row_that_has_no_context_window`

A cached row that carries `supports_tools` but no window - what a catalog entry with a NULL `context_length` produced before the listing fallback existed - must not count as "already known": the launcher has to hydrate again so `/v1/models` can supply the window, and persist it.

### `hydrates_a_known_anthropic_id_that_has_no_stored_row`

A well-known Anthropic id with no cached row must still be fetched: the built-in 200k covers every such id, so letting it answer the skip-check would resolve a fresh config to 200k without a request and the 1M the listing publishes would never be asked for. One fetch, then cached.

### `a_failed_fetch_for_a_known_anthropic_id_still_pins_the_builtin_window`

When that fetch yields nothing - server unreachable, model unlisted - the built-in default still pins a window, so the extra attempt never costs the launch its auto-compact setting.

### `does_not_rehydrate_a_cached_row_that_has_a_context_window`

The other side: a cached row that already publishes a window is an answer, and the launcher must not spend a request re-fetching it.

### `freezes_claude_codes_self_update_when_the_pin_is_enforced`

- `assert_eq!(`: Without these, Claude Code self-updates past the pinned version on launch (rewrites the binary in place — defeats the pin).

## oh_my_pi.rs

### `read_directory_env`

Match the client's directory-affecting dotenv settings without importing keys or executing shell expressions. Pin the result in the child to avoid drift.

- `for (key, value) in parsed.clone() {`: Like OMP, the last assignment in a file wins and canonical names supply legacy aliases before the file is merged with existing environment values.
- `for key in parsed.keys() {`: A repository's dotenv must not select where the launcher writes. Explicit parent-process settings remain authoritative, including an empty profile selecting the default instead of a legacy alias.

### `resolve_dirs`

- `if Path::new(&config_dir).is_absolute()`: OMP joins PI_CONFIG_DIR to homedir; it is a directory name, not an absolute root. Reject ambiguous absolute paths instead of changing homes.

### `directory_settings`

- `read_directory_env(&cwd.join(".env"), &mut env, true)?;`: Bun can autoload project .env before the client module reads its own files.

### `DISABLED_PROVIDERS`

Providers omp probes or lists at every start unless disabled, checked against omp 18.1.21 (`model-registry.ts`, `pi-catalog` descriptors):

- local servers it probes without a key: Ollama (`:11434`), llama.cpp (`127.0.0.1:8080`, the local Tokevo gateway's port) and LM Studio (`:1234`);
- keyless discovery endpoints the capture saw it call: charm-hyper, commandcode, kilo, venice, zenmux, the two Alibaba plans and Qwen Portal;
- `anthropic`, `opencode-go` and `opencode-zen`, whose keyless fallbacks use omp's shared models.dev catalog (`catalog.stencil.so`). This hides the built-in Anthropic provider, in Tokevo-launched sessions only.

`catalog.stencil.so` still gets one ETag-revalidated GET per start: at 18.1.21 every provider on the shared models.dev layer (27 built-in providers plus 6 catalog-only ones) pulls it without a key, so zero would mean hiding almost every built-in provider. That is left to the owner.

`disabledProviders` is a denylist, so a provider a later omp release adds is not covered: recheck this list on every omp version bump.

### `PROJECT_SETTINGS_DIR`

omp's project settings directory under the working directory. omp 18.1.21 fixes it (`CONFIG_DIR_NAME`); OMP_CONFIG_DIR moves only the user's.

### `disabled_providers_in`

The `disabledProviders` array a settings file sets, if it sets one.

### `disabled_providers`

The overlay's `disabledProviders`. omp layers global, then project, then `--config` overlays, and each layer replaces an array from the one below rather than merging it (omp 18.1.21 `Settings#rebuildMerged`). So the overlay starts from the list omp would otherwise have used: the project's (`.omp/config.yml`, merged over `.omp/settings.json`) when it sets one, else the user's global one. Entries may be strings or path-scoped objects. A provider the user configured in models.yml is theirs to use and stays enabled.

### `CACHE_RETENTION_LONG_COST`

What opting in to long omp cache retention does and costs, shown wherever the setting is described.

### `set_long_retention_compat`

The long-retention opt-in for the launcher-owned selected model.

`PI_CACHE_RETENTION=long` alone changes nothing on the wire for a custom Responses provider: omp sends `prompt_cache_retention: "24h"` only when the model's compat declares `supportsLongPromptCacheRetention`, which it auto-detects for api.openai.com and nothing else (omp 18.1.21, measured against a mock). So the opt-in sets both, and opting out removes the compat flag again: the selected Tokevo model entry is the launcher's to write, like its routing fields. Other compat keys are left as the user wrote them.

### `prepare`

- `let cwd = std::env::current_dir().map_err(|e| e.to_string())?;`: omp runs in this directory, so its project settings are read from here.

### `prepare_isolated`

prepare against an empty working directory, so a test never reads the `.omp` project settings of wherever `cargo test` happens to run.

### `prepare_in`

- `let long_retention = config.omp_cache_retention_long.unwrap_or(false);`: A model-level API setting takes precedence over its provider default. Keep capability metadata, but ensure this selected model uses Responses.
- `for value in overrides.values_mut() {`: Aliases can match the selected catalog ID too; remove routing fields from each override while retaining model capabilities and limits.
- `telemetry::set_json_header_refs(provider["headers"].as_object_mut().unwrap(), "oh-my-pi");`: OMP resolves a header value that names a set environment variable, so the registry holds a stable reference and the id rides in the child's environment: an unchanged launch leaves models.yml untouched.
- `let temp = config_files::private_temp("tokevo-oh-my-pi-")?;`: Background model roles use an overlay; do not rewrite the user's settings.
- `"startup": {"checkUpdate": false},`: A Tokevo launch routes every role to Tokevo, so the update check and the startup discovery of other providers are only latency and third-party traffic.
- `plan.args.extend([`: OMP accumulates --config files and uses the last model flag. Place ours last among options, before a native end-of-options marker.
- `plan.unset.extend(telemetry::exporter_env_keys());`: OMP's SDK reads the standard OTEL_\* environment. It emits the run and token-usage events Insights folds as logs; its metrics and spans carry nothing Insights reads, so those exporters stay off. Without a telemetry identity every OTEL_\* key is cleared so a stale shell endpoint cannot receive the client's telemetry.
- `plan.unset.extend(OTLP_COMPRESSION_KEYS.map(String::from));`: omp's protobuf log exporter sends uncompressed bodies unless told otherwise; the OTLP ingest accepts `Content-Encoding: gzip`. A shell's signal-specific value would win over the generic one, so it is cleared.

### `OTLP_COMPRESSION_KEYS`

The generic compression switch the OTel JS SDK reads, then the logs one that overrides it.

### `preserves_yaml_path_other_models_and_routes_roles`

- `assert!(!p.env.iter().any(|(k, _)| k.starts_with("OTEL_")));`: No identity: no exporter, and every OTEL_\* key cleared in the child.

### `identity_enables_logs_only_over_protobuf_with_launch_identity`

- `assert!(plan`: Metrics are off, so the delta preference is cleared rather than set.
- `assert_eq!(env["OTEL_EXPORTER_OTLP_COMPRESSION"], "gzip");`: Log bodies go out gzip-compressed; a shell's logs-only override cannot switch that off.

### `overlay_skips_the_update_check_and_local_and_keyless_discovery`

- `assert!(!disabled.contains(&json!("tokevo")));`: The Tokevo provider itself is never disabled.
- `assert!(!dir.path().join("config.yml").exists());`: The user's own settings file is not created or rewritten.

### `a_projects_own_disabled_providers_are_carried_over_the_global_ones`

- `assert_eq!(disabled(cwd.path())[0], json!("openrouter"));`: No project list: the global one is what omp would have used.
- `std::fs::write(`: A project list replaces the global one in omp, so it is the one carried.
- `std::fs::write(project.join("config.yml"), "disabledProviders: [xai]\n").unwrap();`: config.yml is merged over settings.json, so its list wins.

### `project_agent_override_requires_exported_directory`

- `std::fs::write(`: An exported path wins over a different project-local value.

### `long_cache_retention_is_opt_in_and_reversible`

Long cache retention is an explicit opt-in. Off, the launch sets neither the env override nor the compat flag; on, it sets both, since the env alone sends nothing to a custom Responses provider. Opting out again removes the flag but keeps the user's other compat keys.

- `std::fs::write(&path, "providers: {}\n").unwrap();`: A compat block that held only the launcher's flag is removed with it.

## preflight.rs

Port of lib/launch/preflight.ts — the launch preflight matrix: "which settings are active for this run?" in a few lines.

### `ClaudePinPreflight`

- `pub skipped: bool,`: pin enforcement disabled for this launch

### `PreflightInfo`

- `pub tokevo_mode: bool,`: true = tokevo router, false = native Claude auth
- `pub tags: Vec<String>,`: This launch's normalised `X-Tokevo-Tag` values; shown when non-empty on a Tokevo-routed launch (native Claude sends nothing to Tokevo).

### `renders_the_matrix_for_both_modes`

- `assert!(!native.iter().any(|line| line.starts_with("Tags:")));`: Native Claude never reaches Tokevo, so its tags are not shown.

## slug.rs

Port of lib/launch-model-slug.ts: the /v1/models probe (doubles as the launch-time API-key health check) and three-tier slug matching.

### `fetch_models_listing`

`GET /v1/models` for this endpoint and key, fetched at most once per process. The launch access probe, the native-routing probe, the model metadata fallback and the Codex context window all read this one answer (status, headers and body) instead of each making its own request.

### `prefetch_models_listing`

Start [`fetch_models_listing`] on a background thread; the access probe joins it. `timeout` must be the probe's own: the first caller's governs.

### `probe_tokevo_models`

GET /v1/models doubles as the launch-time API-key health check: 401/403 → Unauthorized (the caller may offer an inline re-auth), any other failure → Unreachable (validation degrades to a warning — it never blocks a launch).

### `match_model_slug`

Resolve a user-typed slug against the catalog, in order of strictness:

1. exact id match            "minimaxai/minimax-m2.7"
2. exact last-segment match  "minimax-m2.7" → "minimaxai/minimax-m2.7"
3. family prefix match       "minimax" → all minimaxai/\* models

All case-insensitive. A family match counts when any path segment of the id starts with the input. A unique candidate resolves; multiple candidates are returned for the caller to disambiguate (interactive picker / error).

### `probe_returns_ok_with_the_model_list`

- `let result = probe_tokevo_models(`: Trailing slash must be stripped from the endpoint.

### `probe_maps_statuses`

- `let result = probe_tokevo_models("http://127.0.0.1:1", "k", Duration::from_secs(1));`: Network failure → unreachable instead of an error.

## repo_tag.rs

Tags a launch with its repository, so that Projects can say what it costs ([ADR-0028](../../../adr/0028-projects-are-names-for-tags-and-keys.md)). Only `tokevo launch` adds the tag. Shell exports and orchestrated runs do not, because an orchestrator profile's own tag must survive.

### `repository_path`

The owner and name from any remote git accepts, or nothing. A form it does not know gives no tag, because it could hold a path or a secret. A one-letter host is a Windows drive. `name::address` is a remote helper.

### `tag_from_remote`

An `@` in the path means that a user name and password were written without a scheme, as in `me:secret@host/owner/name`. Git reads that as a host and a path, so it is refused here.

### `origin`

Asks git, so that worktrees, submodules and `insteadOf` work. Without git, a repository or a remote there is no tag, and nothing is printed.

### `add`

Does not ask git at all when a `repo:` tag is already there. An agent budget with the key `repo` requires exactly one value, and a second one would make the server refuse the request.

## telemetry.rs

Launch identity shared by every agent launcher.

One `tokevo launch` process mints ONE launch id and puts it on both sides of the wire: as a header on every OTLP export (`X-Tokevo-Launch-Id`) and as a header on every inference request the agent makes through Tokevo (same name), plus the `tokevo.launch.id` resource attribute for agents whose SDK copies `OTEL_RESOURCE_ATTRIBUTES` onto every record (Claude Code, Codex CLI, Copilot, OMP, OpenCode). The server stamps it on `token_usage` and on telemetry events, so Insights can join a client session to the metered requests it produced without guessing from time windows. The id is random, never derived from the user, the key or the machine, and identifies nothing but this process.

File-configured agents need the id in a configuration file. Where the agent resolves header values from its environment (OMP), the file holds a stable reference, [`LAUNCH_ENV`], and the launcher passes the id to the child, so relaunching leaves the file byte-identical and a native start between launches sends no launch id rather than the previous launch's. Agents with no such indirection (Codex App, Cowork, Droid, Pi) carry the literal id, which changes on every `tokevo launch`, so their files are still rewritten each time and a native start in between reuses the last id. DeepSeek Harness writes into a fresh temporary directory per launch.

The same builders carry the caller's labels: `--tag` / `TOKEVO_TAG` / `default_tags` become `X-Tokevo-Tag: a,b` on every inference and OTLP header set and `tokevo.tags=a;b` on the resource attributes, and `--no-capture` / `--capture=metadata` / `TOKEVO_CAPTURE` become `X-Tokevo-Capture`. Both are resolved once per process, like the launch id, and both header names are Tokevo-owned: a stale value in a file the launcher wrote before is replaced, never duplicated.

Tags and capture opt-out

### `LAUNCH_HEADER`

The header both the OTLP exporter and the inference client carry.

### `LAUNCH_ENV`

The child environment variable a stable header reference names.

The leading underscore is deliberate. OMP sends a header value that names no set variable as a literal, so a native start (no launcher, no variable) sends this name itself. The server admits a launch id only when it starts with a letter or digit, so it drops this one instead of filing every native start under one shared bogus launch.

### `LAUNCH_RESOURCE_ATTRIBUTE`

The OTel resource attribute for SDKs that honour OTEL_RESOURCE_ATTRIBUTES.

### `PROMPT_CAPTURE_NOTICE`

The preflight line every launcher prints when the organization opted into prompt summaries and this launch will export prompt text.

### `TAG_HEADER`

The caller's labels, comma separated (docs/reference/tags.md server side).

### `CAPTURE_HEADER`

The member's capture opt-out for this launch: `off` or `metadata`.

### `TAGS_RESOURCE_ATTRIBUTE`

The resource attribute the tags ride on for OTLP-only clients, `;` joined.

### `MAX_TAGS`

The server keeps at most this many tags per request; the CLI never sends more.

### `launch_id`

The process-wide launch id: 32 lowercase hex characters (a version-4 UUID without dashes), minted once from the OS random source.

### `CaptureMode`

The member's capture choice for one launch. Absent means the organization's own setting applies unchanged.

- `Off,`: Record nothing for this launch (honoured when the org allows opt-out).
- `Metadata,`: Keep the metadata row, drop request and response content.

### `Attribution`

What one launch labels its traffic with. Resolved once per process.

- `pub tags: Vec<String>,`: Normalised: lower-case, shape-checked, de-duplicated, sorted, ≤ 16.

### `Attribution::tags_label`

`a, b` for humans (preflight, the capture notice).

### `normalize_tag`

One tag the way the server's `NormalizeTag` sees it: trimmed, lower-cased, `^[a-z0-9][a-z0-9._:/@-]{0,63}$`.

### `normalize_tags`

The server's `NormalizeTags`, client side: every value is split on commas, each part normalised, duplicates removed, the result sorted and cut at [`MAX_TAGS`]. Returns the kept tags and the raw parts that were dropped, so the caller can say which labels will never land. Empty parts are nothing, not a drop.

### `resolve_attribution`

Precedence, first present wins: `--tag` flags → `TOKEVO_TAG` → `default_tags` from the config file; `--no-capture`/`--capture` → `TOKEVO_CAPTURE`. Pure so it can be tested without the process environment; returns the warnings the caller prints.

### `init_attribution`

Resolve this process's attribution from the launch flags, the environment and the config file, print any warning to stderr, and freeze it. Called once by `tokevo launch` before any header is built; later calls return the first answer. `config` is the launch's env-aware config (`load_tokevo_config`), read once by the caller; None when it is missing or unreadable, which contributes no tags. The repository tag is added here, after the precedence is settled, so it joins whichever source won.

### `resolve_from_process`

- `let (attribution, warnings) = resolve_attribution(`: The env-aware loader skips the file under the TOKEVO_API_KEY + TOKEVO_BASE_URL bypass; TOKEVO_TAG is read directly so it applies either way.

### `set_test_attribution`

Set this test thread's attribution; every builder on the thread reads it. Tests run one per thread, so a tagged test cannot leak into another.

### `attribution`

This process's attribution. Commands other than `launch` (shell exports, orchestration) never call [`init_attribution`], so the first read resolves from the environment and config file with no flags. Tests read a per-thread value instead, empty unless the test set one.

### `request_headers`

What each request carries: the attribution and, inside `tokevo run`, the run. Only for clients that get their headers in the environment or on the command line.

### `set_json_headers`

Leaves the run out, because some of these maps go into files that stay. A run id left there would have every later request refused once the run is closed. `set_run_header` adds it for OpenCode and DeepSeek Harness, whose configuration lasts for one process.

### `attribution_headers`

The Tokevo-owned label headers this launch sends, in order: the tag list (only with at least one tag) and the capture choice (only when made).

### `capture_notice`

The one-line stderr notice a launch prints when the organization records requests and responses (`data_capture`), so capture is never silent. None when the organization does not capture.

### `is_owned_header`

Header names Tokevo owns on every header set it writes. The two label headers are owned even when this launch sends neither, so a value a previous launch wrote into a client file cannot outlive it.

### `otlp_headers`

`x-api-key=<key>,X-Client-Name=<client>,X-Tokevo-Launch-Id=<id>` — the comma-separated OTLP header list every exporter env block carries, plus `X-Tokevo-Tag` / `X-Tokevo-Capture` when set. The tag list's own commas are percent-encoded: OTEL_EXPORTER_OTLP_HEADERS values are URL-decoded by the SDKs, and a raw comma would split the list.

### `resource_attributes`

`tokevo.launch.id=<id>` (and `tokevo.tags=a;b` when tagged), merged after any OTEL_RESOURCE_ATTRIBUTES the operator already exported so their own keys survive. Ours are appended last; a duplicate key is ours to win.

### `resource_attributes_from_env`

The operator's OTEL_RESOURCE_ATTRIBUTES from this process, with ours added.

### `anthropic_custom_headers`

The `Name: Value` lines Claude Code reads from ANTHROPIC_CUSTOM_HEADERS, newline separated. Any lines the caller passes as `existing` are kept unless they name a header Tokevo owns (client, launch id, tag, capture).

### `merge_attribution_lines`

Adds this launch's tag / capture lines to a `Name: Value` header block the user authored (an orchestrator profile's ANTHROPIC_CUSTOM_HEADERS). A line naming the same header is replaced only when this process has a value for it, so a profile's own tag survives a run started without `--tag` / `TOKEVO_TAG` / `default_tags`.

### `set_json_headers`

Sets the Tokevo-owned headers on a JSON header map (provider configuration files), replacing any case-variant of them and keeping the operator's other headers.

### `set_json_header_refs`

Like [`set_json_headers`], for an agent that resolves a header value naming an environment variable: the launch header holds [`LAUNCH_ENV`], which never changes, and the caller puts the id itself in the child's environment (see [`launch_env`]). The file then stays the same across launches.

### `launch_env`

The child environment entry a [`set_json_header_refs`] file resolves.

### `Signals`

Which OTLP signals an agent's SDK should export. Every launcher declares the set its client actually emits, so the SDK never opens an exporter for a signal Insights cannot fold.

### `exporter_env`

The generic OTEL_\* exporter block for clients whose SDK reads the standard environment (OMP, OpenCode). Empty without a telemetry identity: an exporter with nowhere to deliver is worse than none.

OTEL_EXPORTER_OTLP_ENDPOINT is the \*base\* URL; the SDK appends `/v1/logs`, `/v1/metrics` or `/v1/traces` itself, so the base ends at the user segment exactly like the Claude Code block does.

- `env.insert(`: Standard SDKs default to cumulative sums, which re-state a running total on every flush; the server folds delta points only.

### `exporter_env_keys`

The OTEL_\* keys a launcher owns for generic-SDK clients: everything the Claude block manages plus the traces exporter switch. Cleared when a launch exports nothing, so a stale shell endpoint cannot receive the client's telemetry.

### `header_refs_keep_the_file_stable_and_the_name_unadmittable`

- `assert!(!LAUNCH_ENV.starts_with(|c: char| c.is_ascii_alphanumeric()));`: The server admits a launch id only when it starts with a letter or digit (usagemeta.labelShape), so the bare name a native start sends is dropped rather than recorded.

## timing.rs

Opt-in launch phase timing.

`TOKEVO_LAUNCH_TIMING=1` prints, to stderr, how long each preparation phase of `tokevo launch` took, right after the client process starts. Any other value that is not `0`/`false` is a file path the report is appended to instead, so a full-screen client cannot overwrite it.

Rows carry fixed phase names and durations only: never a URL, header, credential, argument or model id. With the variable unset every call here is a cheap no-op and nothing is printed.

### `Row`

- `at: Duration,`: Offset of the phase's start from the launch start.

### `start`

Start the launch clock. Call once, first thing in `tokevo launch`.

### `record`

Record a phase that began at `began`.

### `phase`

Run `f` as the phase `name`.

### `report`

Write the report. Called once the client process has started (or, for a desktop launcher, once its handoff is done); later calls write nothing.

## attribution_tests.rs

### `file_backed_clients_keep_attribution_and_omp_clears_model_route_overrides`

- `assert_eq!(`: The registry names the variable; the child's environment holds the id, so OMP sends this launch's id and the file never carries one.

### `an_unchanged_omp_launch_does_not_rewrite_the_registry`

A second launch with the same inputs must leave an agent's persistent config untouched (same bytes, same mtime), so the agent's file watcher does not reload. OMP resolves its launch header from the environment, so its registry is stable; agents that cannot (Codex App, Cowork, Droid, Pi) still carry the literal id and are rewritten on every launch.

- `oh_my_pi::prepare_isolated(&cfg, "other-model", &[], dir.path()).unwrap();`: A different model is a real change and is written.

### `jan_carries_the_client_and_launch_id_on_inference_and_telemetry`

- `assert_eq!(get("TOKEVO_API_KEY"), Some("fixture-secret"));`: The key travels in the environment Jan reads it from, never in argv.

### `inference_header_values`

Every header set a launch writes, by path, read back from what the agent would actually see. `None` where the path has no value for that header.

- `let otlp_value = |list: &str| {`: OTLP env header lists: `k=v` pairs, the tag list's commas percent-encoded.

### `every_inference_path_carries_the_tag_header_when_tags_are_set`

- `assert!(claude.env["ANTHROPIC_CUSTOM_HEADERS"].contains(telemetry::launch_id()));`: The launch id is still there, and still last-but-labels on Claude.

## cowork_tests.rs

### `a_profile_claude_sealed_still_matches_the_journal`

- `let mut sealed = config_files::read_object(&path).unwrap();`: What Claude Desktop does on its next start.
- `configure(&normal, &third, &cfg).unwrap();`: Relaunch without a repair prompt, and the key is written fresh.
- `std::fs::write(&path, serde_json::to_string_pretty(&sealed).unwrap()).unwrap();`: Sealed again, then restored without "changed after setup".
- `assert!(!same_json(`: A real edit is still caught.

### `pinned_profile_upgrade_keeps_original_restore_baseline`

- `let mut pinned = config_files::read_object(&path).unwrap();`: Reproduce an older launcher's pinned profile and matching journal.

### `prompt_capture_exports_user_prompts_only_and_only_with_an_identity`

- `let no_identity = profile(json!({}), &Default::default(), true).unwrap();`: No identity means no export at all, so nothing to capture into.

### `rollback_before_states_and_unknown_backups_are_recoverable`

- `std::fs::write(&paths[0], state["files"][0]["before"].as_str().unwrap()).unwrap();`: Simulate one file rolled back to its pre-reconfiguration value.

### `native_profile`

- `let id = meta["appliedId"].as_str()?;`: Mirrors the installed desktop's acceptance rule, not Tokevo's constants.

### `reconcile_tests`

The desktop preference files belong to Claude, which rewrites, resets and deletes them on its own. Tokevo owns a single key there, so that drift is re-applicable — and every remaining conflict is repairable on request.

### `claude_owned_deployment_drift_reapplies_and_keeps_the_true_baseline`

- `configure(&normal, &third, &Default::default()).unwrap();`: Claude changed a key Tokevo owns; writing it again costs the user nothing, so the launch must not stop to ask.

### `a_foreign_deployment_mode_still_asks_before_the_reconcile_repairs_it`

- `doc["deploymentMode"] = json!("managed");`: A value Claude never writes: something other than Claude chose this deployment.
- `assert!(configure(&normal, &third, &Default::default()).is_err());`: Someone chose another deployment: neither reconfiguring nor a plain restore may decide that for them.

### `reconcile_keeps_desktop_profiles_the_user_added_beside_ours`

- `let library = config_files::read_object(&paths[1]).unwrap();`: Their profile outlives ours; nothing of Tokevo's is left behind.

### `reconcile_after_a_legacy_journal_leaves_no_profile_document_behind`

- `let state_path = third.join("tokevo-restore.json");`: Rewrite the journal as the pre-UUID release wrote it, then strand the UUID document beside it so both ids are present.

### `only_tokevos_own_key_makes_a_desktop_file_reapplyable`

- `assert!(desktop_reapplyable(Some(r#"{"deploymentMode":"1p"}"#)));`: Claude 2.x writes "1p" itself when the user switches to Claude.ai.

### `claude_switching_itself_to_claude_ai_is_reapplied_and_restorable`

- `let mut doc = config_files::read_object(&path).unwrap();`: What Claude 2.x writes when the user picks Claude.ai sign-in.
- `configure(&normal, &third, &Default::default()).unwrap();`: An explicit launch switches back without asking.
- `let mut doc = config_files::read_object(&path).unwrap();`: A plain restore accepts Claude's own switch and keeps the newer edit.

### `stale_credential_sources_from_newer_desktops_are_removed`

- `assert_eq!(data["inferenceGatewayManagedClaudeCode"], true);`: A feature flag, not a credential source: the user's choice stays.

### `multi_tag_launches_carry_tags_as_a_resource_attribute`

- `telemetry::set_test_attribution(telemetry::Attribution::default());`: An untagged relaunch removes the stale tags, and an empty map.

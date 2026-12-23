# Codex CLI through Tokevo

Run `tokevo launch codex --model <catalog-id>`. Client arguments follow `--`, for example `-- resume <session-id>` or `-- exec "summarize this repository"`.

When Codex is missing, the launcher installs the pinned release, `@openai/codex@0.167.0`; an existing install is never changed. The oldest supported version is 0.150.0. The launch warns below that floor, prints a note when Codex is newer than the reviewed version, and never blocks (`src/launch/client_versions.rs`). `--check` names the reviewed version without running Codex.

## Configuration

Per-run `-c` overrides select the `tokevo` provider on `/v1/responses`. `HOME`, `USERPROFILE` and `CODEX_HOME` are preserved, and with them sessions, skills, MCP, permissions and project configuration. Resume and fork history is filtered to sessions of the `tokevo` provider; resume by session id still works. Explicit `-c` overrides after `--` take precedence; selecting another provider is outside Tokevo metering.

The launcher installs its reference at `CODEX_HOME/skills/tokevo-cli/SKILL.md` only when absent, unless `--no-install-skills` is given. Existing skills and the global `AGENTS.md` are preserved.

From Codex 0.157 the terminal client attaches to a shared background app-server unless a launch carries a non-`features.*` `-c` override. Tokevo's launches always do, which keeps this launch's provider, headers and telemetry in its own process (a test enforces it).

## Choosing a model

An interactive launch without `--model` lists the Tokevo catalog, grouped by vendor with the saved default preselected. The pick applies to that session only, except that the first pick is saved when there is no saved default. A model named after `--` (`-m` or `-c model=`), a noninteractive launch or an unreadable catalog skips the list. A noninteractive launch with no default starts with a warning; Codex's own default is an OpenAI id that Tokevo does not list.

When the catalog is readable, the launch checks the model Codex will actually request, following Codex's precedence: `-m`/`--model` after `--`, the active profile's `model`, `-c model=`, the launch model, then `model` in `config.toml`.

- A model inherited from Codex's own settings that the catalog does not list stops the launch. So does a saved default that left the catalog, when there is no terminal to choose another and no model is named after `--`.
- A model named after `--` replaces the saved default and only warns, as `--model` does.
- An active profile's `model` beats `-c model=`, so the launch also overrides `profiles.<name>.model`. A profile name containing a dot cannot be addressed by `-c` and is checked instead.

## Retries

The provider sets `request_max_retries = 1`, `stream_max_retries = 2` and `stream_idle_timeout_ms = 300000`, which matches core's default stream idle timeout. Codex treats 401, 402, 404, 422, 502, 504 and most 403 and 503 replies as retryable, so its own defaults (4 and 5) repeat a credit refusal many times. The gateway and core already retry and fail over upstream.

| Reply | POSTs |
|---|---|
| 4xx except 429 | 3 |
| 5xx | 6 |
| 429 | 1 (final) |
| 401 with a stored ChatGPT login in the same `CODEX_HOME` | up to 9, because Codex refreshes that login before each re-send |

`features.unbounded_connection_retries=false` makes a refused or reset connection fail after the bounded retries instead of looping on "Reconnecting... waiting for network".

From Codex 0.158 both retry layers also wait for a response's `Retry-After`, so a 503 `billing_unavailable` with `Retry-After: 5` holds a turn for about 25 s. Core caps a relayed upstream 5xx `Retry-After` at 60 s. A relayed 429 keeps the provider's value because Codex never waits on one.

## Context window and background models

Codex has no metadata for most catalog ids and falls back to a 272,000-token window. An id whose last path segment matches one of its built-in models inherits that model's metadata. When `/v1/models` gives the selected model's `context_length`, the launch passes it as `model_context_window` and sets `model_auto_compact_token_limit` to 90% of it, Codex's own ratio. Codex caps the window at the matched model's maximum (272,000 for the fallback). With an unreachable catalog its defaults apply.

Codex still prints `Model metadata for <id> not found. Defaulting to fallback metadata` for an unmatched id. Only a full `model_catalog_json` would replace the fallback, and every entry must carry Codex's complete base instructions, so the launcher does not write one.

The memory pipeline otherwise asks for OpenAI-only ids, so the launch sets `memories.extract_model` and `memories.consolidation_model` to the launch model. Memories stay off unless the user enabled them. The Guardian auto-review mode always requests `codex-auto-review` and has no setting to change it.

## Credentials in tool processes

Codex passes its whole environment to shell tools by default. The launch uses `shell_environment_policy` to keep `TOKEVO_API_KEY` and `OTEL_EXPORTER_OTLP_HEADERS` out of them. It writes whichever shape the user's `config.toml` already uses (the `filters` table, or the legacy `exclude` list with the user's entries plus ours), because the other shape would displace the user's. A policy in a project-level `.codex/config.toml` is not read by the launcher; if it uses the other shape, the launch's override displaces it for that run.

`CODEX_ACCESS_TOKEN` is cleared so Codex does not load an OpenAI login at startup. Neither argv nor a generated config contains a key.

## Telemetry

- Logs and metrics use their own user-scoped OTLP URLs. The trace exporter is `none`, because Codex spans carry nothing Insights reads.
- `otel.log_user_prompt` follows the organization's Insights prompt-summaries switch.
- `otel.log_agent_responses` and `otel.log_guardian_assessments` are pinned off whatever the user's config says, because that switch covers prompts only.
- An unavailable user identity turns these exporters off without blocking server-metered inference.
- OTLP credentials travel in the child environment. The upstream [exporter](https://github.com/open-telemetry/opentelemetry-rust/blob/main/opentelemetry-otlp/src/exporter/http/mod.rs) merges environment headers after configured ones; an empty header table does not suppress `OTEL_EXPORTER_OTLP_HEADERS`.

Hosted tools, images and reasoning require upstream support.

References: [Codex configuration](https://developers.openai.com/codex/config-advanced/), [configuration schema](https://developers.openai.com/codex/config-schema.json).

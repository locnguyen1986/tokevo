# Codex App through Tokevo

Save an account with `tokevo auth`, then run `tokevo launch codex-app --model <catalog-id>`. An environment-only login is not enough, because the desktop app reads the saved key.

On macOS the launcher opens the `com.openai.codex` bundle, named ChatGPT.app (the classic ChatGPT app is `com.openai.chat`). On Windows it uses the installed `OpenAI.Codex` package identity, displayed as ChatGPT; the Beta package `OpenAI.CodexBeta` is not matched. Set `TOKEVO_CODEX_APP` to an absolute executable path for a nonstandard installation.

The reviewed version is `OpenAI.Codex` 26.1103.7773.0 and the oldest supported one is 26.901.6511.0. The launch compares the installed version, warns below the floor and never blocks (`src/launch/client_versions.rs`).

New tasks in a running app pick up the provider and model on their own. Telemetry settings apply only after the app fully quits and reopens, so a key rotation leaves OTLP on the old key until then. Tokevo does not terminate active tasks.

## What it changes

The launcher edits the shared `CODEX_HOME/config.toml` (default `~/.codex/config.toml`) and selects a separate provider, `tokevo-app`. This also changes the default for plain Codex CLI and the Codex IDE extension until restored. Their requests carry the app's `X-Client-Name`, and the server relabels a request whose Codex User-Agent names the other Codex client (`clientidentity.Reconcile`). Existing MCP, approvals, sessions, skills and `auth.json` remain.

**Credentials.** The provider authenticates through a command: a helper that reads the saved Tokevo key and checks the endpoint, band and SHA-256 key fingerprint. It refuses a replaced key, so inference cannot silently switch accounts while OTLP still uses the old key; run the launcher again after a rotation or account change. Codex may cache the previous token for up to five minutes. The helper makes no network request. Keep the installed `tokevo` executable at its path.

**Retries.** The provider table has the same bounds as the [CLI launch](codex-cli.md#retries). The CLI also turns off `features.unbounded_connection_retries`, but that feature is global to Codex and would change the user's other providers, so the app keeps its endless "Reconnecting..." loop when the gateway refuses connections. Quit the task or the app to stop it.

**Background models and window.** `memories.extract_model` and `memories.consolidation_model` use the launch model. `model_context_window` and `model_auto_compact_token_limit` come from the catalog, and are left unset when it has no context length. The Guardian auto-review mode always requests `codex-auto-review`.

**Telemetry.** Desktop processes may not inherit terminal variables and the exporter schema has no command-backed credential, so OTLP authentication is stored in the private TOML. Treat the TOML and the restore journal as credentials. Logs and metrics use per-user endpoints and the trace exporter is `none`. `otel.log_user_prompt` follows the organization's Insights prompt-summaries switch; `otel.log_agent_responses` and `otel.log_guardian_assessments` are pinned to `false`. Inherited OTLP overrides are cleared only for a direct `TOKEVO_CODEX_APP` launch: a Start-menu or `open -b` activation does not pass the launcher's environment, so a persisted user-level `OTEL_EXPORTER_OTLP_*HEADERS` variable still extends the TOML headers there.

## Models

An explicit model and the saved default both resolve against the catalog, and an unknown model is rejected before anything is written. When the catalog is unreachable, the launch warns and continues. Use the full catalog id, such as `openai/example-model`.

The app's picker lists Codex's built-in OpenAI models, not Tokevo's catalog, because Codex expects its own `{"models":[...]}` format and logs `failed to decode models response`. Picking one sends its bare id, which Tokevo serves as the catalog's one model carrying it under a vendor namespace ([bare model ids](../../tokevo-services/docs/reference/models.md#bare-model-ids)); one the catalog does not carry answers 404 `model not found`. Choose any other catalog model with `--model`. A pick in the app is written into the owned `model` key, which the next launch reports as drift.

Existing tasks keep their own model ID. Select the catalog id in the task, or start a new task after fully reopening the app.

## Restore and conflicts

`tokevo launch codex-app --restore` undoes the managed settings offline. Relaunch and restore accept TOML formatting changes and preserve unrelated preferences, MCP entries and permissions. With no unrelated edits, restore returns the exact original TOML; a config reset to only Tokevo-owned values gets the full recorded baseline back. A successful restore removes the journal and the matching backup.

Edits to the model, selected provider, Tokevo provider definition or managed telemetry fields stop the launch and offer to reconcile:

```
⚠ Codex settings changed since launch; restore or reconcile those edits before reconfiguring
? Rebuild the Tokevo Codex settings and launch?
  › Yes — restore your saved baseline, reapply Tokevo, then launch
    No — leave every file untouched and exit
```

Accepting returns the managed values to their baseline (the journal's `original`, else `config.toml.tokevo-backup`, else by stripping only the values Tokevo owns), configures again and launches. Everything else survives. Declining writes nothing. `--restore` offers the same prompt when drift blocks it. Noninteractive sessions get an error instead; `TOKEVO_AUTO_RECONCILE=1` authorizes the repair unattended.

Managed settings are never adopted as the original when the journal is missing or malformed, and unknown backup edits are kept for manual reconciliation. Restore can be retried after an interrupted cleanup: the journal records the exact restored content before writing it, and recovery files are kept until the original or that recorded content is present.

## Limits

- A custom `CODEX_HOME` may not reach the app through a bundle or Start-menu launch, and this is not verified on a desktop. Use the default home, or launch a fully closed app through `TOKEVO_CODEX_APP`.
- In the app's WSL mode the Linux CLI reads the same `config.toml` but cannot run the Windows `tokevo.exe` helper, so every turn fails. Use the Windows agent mode (not live-verified).
- Cloud tasks and account-hosted features depend on the app's own account and may not use a custom provider.

Reference: [configuration schema](https://developers.openai.com/codex/config-schema.json).

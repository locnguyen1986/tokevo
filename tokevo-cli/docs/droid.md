# Droid through Tokevo

Run `tokevo launch droid --model <catalog-id>`. Arguments after `--` pass to Droid, including `exec`, resume and tool options. When Droid is missing, the launcher installs the pinned npm release, `droid@1.6.1` (`src/launch/adapter.rs`); existing standalone installations also work. Factory account requirements still apply, including for `exec`.

## What it changes

The launcher merges one custom model into `~/.factory/settings.json`, following the [custom-model contract](https://docs.factory.ai/model-independence/byok). The entry uses Chat Completions, the server's `/v1` URL and `${TOKEVO_API_KEY}`; the real key travels in the child environment.

It updates the `model` default and the compatibility `sessionDefaultSettings.model`, and passes `--model` for interactive and `exec` runs, after the `exec` subcommand. Management commands, resume, help and version keep their native argument order. The default persists, so launch through Tokevo to supply its key.

Other custom models, permissions, reasoning preferences and non-authentication headers remain. Stale key helpers, cloud auth and authentication headers are removed only from the Tokevo entry. Factory managed policies and local or project settings keep their precedence; explicit model flags, spec and worker models and resumed sessions can choose other routes.

Droid derives a custom model's id from its display name and occurrence, so the first Tokevo entry is `custom:Tokevo-0`. Droid may add `id` and `index` fields; repeat launches recognise the entry by its name and attribution header. Duplicate managed entries, a conflicting Tokevo display name, or another entry with the same API model ID are refused before writing.

## Credentials and backup

Droid can write the expanded key into its settings during startup. Tokevo restores the environment reference after a normal exit or spawn failure when the exact key still matches. A forced kill or a detached child can leave the key behind, so treat the settings and backups as credentials.

The first original file is saved as `settings.json.tokevo-backup`. Quit Droid before restoring it by hand. Avoid editing the settings while launching, because concurrent edits are not merged. Invalid configuration is rejected before writing.

Tokevo meters inference under the caller's key; no client telemetry exporter is configured. Tools, images, reasoning and caching depend on the model's Chat Completions support.

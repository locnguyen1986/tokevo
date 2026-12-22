# Droid through Tokevo

Plan: merge one Tokevo custom model into current Factory settings, select it,
preserve other models and session preferences, and pass credentials by environment.

The launcher installs the official `droid` npm package at the pinned release
(`droid@1.6.1`, `src/launch/adapter.rs`) when missing; existing
standalone installations are also supported. See [installation](https://docs.factory.ai/droid-cli/cli-reference). Run
`tokevo launch droid --model <catalog-id>`. Arguments after `--` pass to Droid,
including `exec`, resume and tool options. Factory account requirements still apply.

The launcher updates `~/.factory/settings.json` using the current
[custom-model contract](https://docs.factory.ai/model-independence/byok).
The Tokevo entry uses Chat Completions, the configured server's `/v1` URL and
`${TOKEVO_API_KEY}`. Tokevo passes the real key through the child environment. Droid 0.213 can persist
the expanded key during startup; Tokevo restores its environment reference after
normal child exit or spawn failure when the exact key still matches. A forced kill
or a detached child can leave the native persisted key; treat settings and backups
as credentials.
The current `model` default and compatibility `sessionDefaultSettings.model`
are updated, and `--model` selects it for interactive/exec invocations.
Management commands and resume retain their native argument order. The default persists; launch through Tokevo to supply its key.
Other custom models, permissions, reasoning preferences and non-authentication
headers remain intact. Stale key helpers, cloud auth and authentication headers
are removed only from the Tokevo entry. Factory account/managed policies and
local/project settings retain their precedence. Explicit model flags, spec/worker
models and resumed sessions can choose other routes. Avoid simultaneous settings
edits while launching; the original backup does not merge concurrent edits.
The first original file is saved as `settings.json.tokevo-backup`; quit Droid
before restoring it manually. Invalid configuration is rejected before writing.

API inference is metered by the Tokevo server under the caller key. No unverified
client telemetry exporter is enabled. Tools, images, reasoning and caching depend
on the selected model's Chat Completions support. Local unit tests cover repeated
merges, preservation, secret indirection, backups and invalid files. Live inference
and telemetry ingestion have not been exercised.

Factory documents `${VAR_NAME}` expansion for `apiKey` in settings.json. Droid
0.213 derives custom IDs from the display name and the occurrence of that name:
`custom:Tokevo-0` for the first Tokevo entry, independently of other model names.
Tokevo selects that ID without persisting internal `id` or `index` fields.
Native normalization can add those fields and expand the key; repeat launches
recognize the Tokevo name plus its attribution header, preserving user model
capabilities and replacing stale authentication. Duplicate managed entries, a conflicting Tokevo display name, or
another entry with the same API model ID are refused before writing.

`exec` precedes its model arguments; help/version flags reach Droid's native
command dispatch. [Windows validation](windows-client-validation.md) verified
repeated launches and cleanup, but live execution still needs a Factory account.
Backups append `.tokevo-backup` to the full filename. See the
[BYOK reference](https://docs.factory.ai/model-independence/byok).

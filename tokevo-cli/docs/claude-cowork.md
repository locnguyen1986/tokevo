# Claude Desktop (Cowork) through Tokevo

With Claude Desktop installed on macOS or Windows, run `tokevo launch claude-desktop`. Then fully quit and reopen Claude if it was running; active tasks are not killed. The older name `claude-cowork` still works and prints a note. Requests and telemetry carry `X-Client-Name: claude-cowork`, which the server's client identity, OTLP adapters and Insights key on.

The reviewed version is Claude Desktop 5.11492.5 and the oldest supported one is 2.7032.0. The launch compares the installed version, warns below the floor and never blocks (`src/launch/client_versions.rs`). Each Claude Desktop build bundles its own Claude Code for Cowork sessions, so Tokevo's Claude Code pin does not apply.

## Models

Claude fills its model picker from the gateway's authenticated `GET /v1/models` at startup. `--model` is rejected and the CLI's saved default has no effect; choose a model inside Claude.

The [gateway discovery contract](https://claude.com/docs/third-party/claude-desktop/gateway#models) keeps only recognizable Claude ids and entries the gateway marks with `anthropic_family_tier`. Do not relabel other models to pass that filter. If nothing is eligible the picker is empty; Tokevo installs no fallback. The model needs a Messages route with streaming and tool use, so the demo stub, which speaks only Chat Completions, cannot run Cowork. A 1M context option appears only when the gateway lists `max_input_tokens` of at least 1,000,000 or `supports_1m`.

A conversation that kept an unavailable model, such as `claude-opus-5[1m]`, is not repaired by relaunching: change it in the picker or start a new task.

## Files it manages

| File, under the data root | Managed |
|---|---|
| `Claude-3p/configLibrary/8b92564c-7eaf-41ab-a34c-68e6b6f412d0.json` | The Tokevo profile |
| `Claude-3p/configLibrary/_meta.json` | Profile selection (`appliedId`) |
| `Claude-3p/claude_desktop_config.json` | `deploymentMode` only |
| `Claude/claude_desktop_config.json` | `deploymentMode` only; Claude 2.x and later never read it, and it stays managed so existing restore journals keep validating |

The data root is `~/Library/Application Support` on macOS and `%LOCALAPPDATA%` on Windows, where the MSIX manifest excludes `Claude-3p` from file-system virtualization. `TOKEVO_CLAUDE_DESKTOP_DATA` selects another absolute parent; it changes which files Tokevo targets, not where the app keeps its data. A `CLAUDE_USER_DATA_DIR` set for the app is not followed, and other release channels such as Claude Nest are not configured. Set `TOKEVO_CLAUDE_DESKTOP` to an absolute executable for a nonstandard install.

Claude opens its third-party deployment because the applied profile sets `inferenceProvider`; this affects the regular desktop app too. The loader ignores an `appliedId` that is not a UUID and falls back to Claude sign-in, which is why the profile has a fixed UUID. Relaunching migrates the older `tokevo` profile through its journal.

Other profiles, MCP configuration, permissions and egress policy are preserved. Organization-managed policy takes precedence over local configuration. The launcher does not enable auto mode, wildcard network access or permission bypass.

## The profile

- **Credential.** The profile holds the Tokevo API key and uses bearer authentication. Treat the profile, backups and restore state as credentials. On every start Claude replaces plaintext secrets in it with a `__sealed__:v1:` value; the journal comparison treats a sealed string as equal to any string in the same place, and a relaunch writes the key again for Claude to seal.
- **Discovery.** It sets `modelDiscoveryEnabled=true` and removes `inferenceModels`, which would override discovery, and `modelPrefer1mContext`.
- **Chat tab.** It sets `desktopHome: "standard"`. This replaces `chatTabEnabled`, which Claude stops accepting on 2026-12-17: a `true` written by an older launcher is dropped and a user's `false` is kept.
- **Removed settings.** Stale credential helpers (including `inferenceCredentialHelperArgs` and `inferenceCredentialHelperWindows`), OIDC and identity-provider settings (`inferenceIdpOidc`, `inferenceIdpAuthFlow`), and the headers `Authorization`, `Proxy-Authorization`, `x-api-key`, `api-key`, `x-auth-token`, `x-access-token` and `Cookie` in any case. `inferenceGatewayManagedClaudeCode` is a feature flag and is kept. Remove credentials carried under any other custom header yourself.

The launcher clears Anthropic endpoint, auth and model variables from the process it starts. A Start-menu or `open` activation does not pass that environment, and the app sets the gateway URL, token and headers for its own sessions from the profile.

## Telemetry

Logs, metrics and explicitly enabled traces use the authenticated per-user OTLP endpoint with `otlpAuthMode=inference-credential` and HTTP/protobuf. The desktop's own events go to `<endpoint>/v1/logs` as JSON whatever `otlpProtocol` says. `otlpContentCapture` is empty unless the organization's Insights prompt-summaries switch is on, when it is `["userPrompts"]`. A missing user identity leaves export off.

Claude Desktop omits any OTLP header whose value contains a comma, so tags also travel as the `tokevo.tags=a;b` entry of `otlpResourceAttributes`; the user's other entries are kept. Cost shown in Claude is a client estimate, not a Tokevo charge.

## Restore and conflicts

`tokevo launch claude-desktop --restore` restores the prior files offline. It checks every file first and preserves unrelated desktop preferences and MCP settings.

Claude rewrites, resets and deletes its own preference files, so these cases are repaired without a prompt:

- `deploymentMode` absent, deleted with its file, already `3p`, or `1p`. Claude writes `1p` when the user switches back to Claude.ai sign-in; the launch prints a notice and switches it to the Tokevo deployment, and `--restore` accepts it.
- Formatting-only changes: JSON values are compared, not bytes.

Every other conflict asks: a foreign deployment mode, an edited profile or config-library document, a missing or malformed journal, or a backup that disagrees.

```
⚠ …/claude_desktop_config.json changed since setup; restore or reconcile edits before reconfiguring
? Rebuild the Tokevo Cowork configuration and launch?
  › Yes — restore your saved baseline, reapply Tokevo, then launch
    No — leave every file untouched and exit
```

Accepting rebuilds from the recorded baseline (the journal's `original`, else the private `.tokevo-backup`, else by stripping only the keys Tokevo owns), configures again and launches. Everything Tokevo does not own survives, and a later `--restore` still returns the original baseline. Declining writes nothing. `--restore` offers the same prompt. Noninteractive sessions get an error instead; `TOKEVO_AUTO_RECONCILE=1` authorizes the repair unattended.

- The profile and selection metadata are checked as whole documents.
- Already-managed settings are never adopted as an original baseline, and reconfiguration does not back up managed profiles.
- The journal is written before the files, so recovery works after a partial write. Files already restored are accepted on retry, while conflicting edits still stop it.
- Restore recreates a missing preferences file, or one reset to only the managed flag, from its recorded content. Any other replacement must match a complete recorded state.
- A successful restore removes matching backups and the journal. Unknown backup edits stop it.

A saved profile or a filled picker does not prove inference. Subscription-only, remote and hosted connector features keep Claude's own requirements.

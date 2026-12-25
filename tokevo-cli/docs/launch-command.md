# `tokevo launch`

`tokevo launch <tool> --model <catalog-id> [-- client-arguments]` starts a coding agent on your Tokevo endpoint. Log in with `tokevo auth` first, or put `TOKEVO_API_KEY` and `TOKEVO_BASE_URL` in the process environment; when both are set the CLI ignores its config file. Do not put credentials in command arguments or committed files. For a stack on your own machine, see [Claude Code against a local stack](claude-code.md#against-a-local-stack).

## Tools

| Tool | API | Configuration and native features | Guide |
|---|---|---|---|
| `claude` | Messages | Private per-run settings overlay; user/project settings, plugins, MCP and permissions retained | [Claude Code](claude-code.md) |
| `opencode` | Chat Completions | Merged inline provider, primary and small models; project files preserved | [OpenCode](opencode.md) |
| `deepseek-harness` | Chat Completions | `dsh web --patch`, private overlay of the default-model and provider entries; profiles and sessions retained | [DeepSeek Harness](deepseek-harness.md) |
| `codex-app` | Responses | Persistent desktop provider with a credential helper bound to endpoint, band and key fingerprint, and a restore journal | [Codex App](codex-app.md) |
| `codex` | Responses | Per-invocation provider overrides; the actual `CODEX_HOME`, sessions, instructions and skills retained | [Codex CLI](codex-cli.md) |
| `copilot` | Responses | Custom-provider environment; GitHub auth and native tools retained | [Copilot CLI](copilot.md) |
| `droid` | Chat Completions | Merged custom model, environment key reference, backup | [Droid](droid.md) |
| `oh-my-pi` | Responses | Merged provider registry and temporary model-role overlay; profile paths pinned | [Oh My Pi](oh-my-pi.md) |
| `claude-desktop` | Messages | Desktop third-party deployment profile; `/v1/models` discovery, private credential file and restore journal | [Claude Desktop (Cowork)](claude-cowork.md) |
| `pi` | Responses | Legacy Pi provider and settings under the Pi agent home | [Attribution](attribution.md) |
| `jan-agent` | Chat Completions | Built-in `tokevo` provider supplied at run time; nothing written to `~/.jan`; launch gated on the `jan cli agent status` capability report | [Jan Agent](jan.md) |

Tools execute in the client. Tokevo forwards inference and meters it; it does not run shell commands or MCP tools for these clients. Streaming, images, reasoning, tool calling and long contexts need a compatible model and provider. Subscription, hosted connector and remote features keep the client's own requirements. Installing and configuring a client does not certify every version of it.

## Choosing a model

The tool positional is always an agent name; a model is chosen only with `--model`. Use `tokevo launch claude --model minimax`, not `tokevo launch minimax`. Any other word fails with `Unknown tool '<word>'` before authentication, updates, installs or network calls, and exits with status 1.

`--model` resolves against the online catalog: exact id, short form or family prefix. An ambiguous prefix opens a picker. Codex App reports a model outside the catalog as `Unknown model '<id>'` and lists the catalog.

Without `--model`:

- **Claude Code** uses its native default or a picker for the session; see [Claude Code](claude-code.md#choosing-a-model).
- **Claude Desktop** takes no `--model`: choose the model inside Claude.
- **Codex CLI** lists the catalog in an interactive launch, for that session only.
- **Every other agent** uses the saved default. Login does not choose one, so the first interactive launch that needs it asks and saves the pick. Without a terminal or a readable catalog it warns and continues, and an agent that requires a model stops with `Select a model with --model <catalog-id>`.

Pickers group models by vendor (a server `group` field wins when present) and sort A to Z inside each group, with numbers sorted numerically and an alias after its base model. They show the display name, context window and an `alias` tag.

## Claude options

Model selection, the version pin, saved preferences and the settings overlay are described in [Claude Code](claude-code.md). `--native` conflicts with routed-model options, `--advanced-mode` reviews the per-run settings, and `--agent-type` accepts the presets listed by the CLI. Claude-only flags are rejected for other tools before any update, authentication or installation, both in a normal launch and with `--check`.

## Tags and data capture

`--tag <tag>` labels every request and telemetry export of one launch, for every agent. Repeat it (`--tag exp-42 --tag team:robotics`) or give a comma list. The first source present wins, and sources are not merged:

1. `--tag`
2. `TOKEVO_TAG` (comma list), read even when `TOKEVO_API_KEY` and `TOKEVO_BASE_URL` bypass the config file
3. The saved `default_tags` (`tokevo config set-tag exp-42 team:robotics`, `tokevo config clear-tag`, shown by `tokevo config show`)

Tags are normalised exactly as the server does: split on commas, trimmed, lower-cased, kept only when they match `^[a-z0-9][a-z0-9._:/@-]{0,63}$`, de-duplicated, sorted, at most 16. Anything else is dropped with a warning; a bad tag never fails a launch. The launch prints the resulting `Tags:` line. The server adds the organization's default capture tags to data capture records only; `token_usage` keeps the request's own tags, which take priority at the 16-tag cap. Tags are labels for Analytics, never authorization, routing or pricing.

From a git repository the launch adds one tag to that set: `repo:<owner>/<name>`, read with `git remote get-url origin` in the working directory (`src/launch/repo_tag.rs`). [Projects](../../tokevo-services/docs/reference/projects.md) uses it to say what a repository costs. Only the path of the remote is sent. The user name, password, host and port are cut off, and a local path, a `file://` address or a path with fewer than two parts gives no tag. Nothing is added when the tags already hold a `repo:` tag, when there are 16 already, when there is no remote, or when the result is not a valid tag. Turn it off with `tokevo config set repo_tag false`, or with `TOKEVO_REPO_TAG=off` for one shell; the variable wins over the saved setting, and `=on` turns it back on.

When the organization has `data_capture` on, every routed launch prints a one-line notice on stderr. `--no-capture` sends `X-Tokevo-Capture: off`, honoured only when the organization allows member opt-out. `--capture=metadata` keeps the usage row and omits content. `TOKEVO_CAPTURE=off|metadata` is the environment fallback. A failed feature fetch reads as off and never blocks the launch. [Attribution](attribution.md) has the wire format per client.

`tokevo config claude` writes shell exports with the default tags at write time and no launch id; use `tokevo launch claude --tag ...` to tag a run.

## Offline check

`tokevo launch claude --model example/model --check`, and the same for other tools, inspects local configuration before any network, update, install, write or launch. It does not check the server, catalog membership, installed versions, telemetry or settlement, and does not resolve `--model`.

For `codex`, `codex-app` and `claude-desktop` it also prints the client version the launcher was reviewed against and the oldest supported one (`src/launch/client_versions.rs`). The installed version is compared at launch: below the floor it warns, newer than the review it prints a note, and it never blocks. The `client-upstream-watch` workflow opens an issue when an upstream release moves past a reviewed version.

## Desktop restore

`tokevo launch codex-app --restore` and `tokevo launch claude-desktop --restore` restore the prior configuration offline. Quit and reopen the desktop app yourself; the launcher does not terminate active tasks. Restore preserves unrelated settings and stops on conflicting edits; read the client's guide before handling private backups or journals by hand.

## Network before the agent starts

A launch starts its reads in parallel, before the self-update check, and waits for each one once:

| Read | Deadline | On failure |
|---|---|---|
| `GET /v1/models` (key check, native routing, context window) | 5 s | See the client's guide |
| `GET /v1/me/org-features` | 2.5 s | Reads as off |
| `GET /auth/me` (only when telemetry needs a user id that is not saved) | 5 s | Client telemetry is off for that launch |
| Release manifest, for the Claude Code pin | 2 s | An old copy, else the built-in pin |
| Self-update check (6 h cooldown) | 10 s for the manifest, 300 s for the binary | The launch continues |

Requests have a 10 s connect timeout and a 60 s limit on any single read or write.

The manifest is kept in a private copy under the config directory (`cache/cli-manifest-<hash>.json`). Under 10 minutes old it is used with no request; up to 7 days old it is used at once and refreshed in the background, so a changed pin reaches the next launch. The model list and organization features are never cached on disk: a cached list would skip the API-key check, and the features decide whether prompt text leaves the machine.

The self-update check and the manifest read the release source (`TOKEVO_RELEASES_URL`, by default the latest GitHub Release of `locnguyen1986/tokevo`), never the gateway. An air-gapped machine needs `TOKEVO_DISABLE_AUTO_UPDATE=1` or a mirror.

`TOKEVO_LAUNCH_TIMING=1` prints how long each preparation phase took to stderr once the client has started. Any other value except `0`/`false` is a file path the report is appended to. It holds phase names and durations only.

## Usage and telemetry

The server records requests, tokens and cost; client logs, metrics and traces are supplemental activity and never usage. A launch alone is not usage. Exporters differ by client, and generic OTEL variables do not add telemetry to a client without one. See [tool analytics and governance](../../tokevo-services/docs/reference/client-telemetry.md) and [attribution](attribution.md).

A rejected API key may prompt for a new login on an interactive terminal. `--debug` prints diagnostics. Pool, issue and tracking flags are not supported and are rejected before the `--` separator.

## Windows

- npm installs an extensionless Unix script beside each `.cmd` shim. Tokevo selects the Windows executable or batch shim, because starting the script fails with Win32 error 193.
- The Codex desktop app is found by its package identity, since its display name is ChatGPT.
- Reopen a terminal after an installer adds a PATH entry.
- `--version` or `--help` working does not prove inference, and some clients exit 0 after an API error. Check the client's output and `tokevo usage`.

## Source

`src/launch/mod.rs`, the client adapters beside it, `src/claude/runtime.rs` and `src/claude/settings.rs`. To add or upgrade a client, follow the [tool integration skill](../../.agents/skills/tokevo-tool-integration/SKILL.md).

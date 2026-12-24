# Claude Code through Tokevo

`tokevo launch claude` starts Claude Code with its Messages requests routed through your Tokevo gateway, where they are priced and metered. Flags shared by every tool are in the [launch reference](launch-command.md).

## Choosing a model

- **No `--model`, native routing configured on the server:** the session uses Claude Code's own default (`--model default`) through the server's Messages route and pool policy. Saved Tokevo model defaults and inherited model overrides (tier, subagent, custom model, context) are ignored. The CLI never receives a pool credential.
- **No `--model`, native routing not configured:** an interactive launch offers the catalog, grouped by vendor with context windows, and highlights the saved default. The choice applies to this session only and pins every tier and subagent. Pick a model compatible with Anthropic Messages. A noninteractive launch needs an explicit `--model`.
- **`--model <catalog-id>`** (exact id, short form or family prefix) or `--model-selection`: pins Tokevo catalog models. The `minimax`, `research`, `preview` and `qa` values of `--agent-type` also pin a model; `claude` and `codex` do not.
- **`--native`:** uses the machine's Claude authentication and is outside Tokevo metering.
- **After `--`:** arguments belong to Claude Code (resume, print, plugins, MCP, permissions), so `tokevo launch claude -- --model haiku` is kept as an explicit choice for the run.

Network or authentication errors and an empty catalog stop the launch; they are not treated as native routing being unconfigured. The server still needs a route for whichever model results. Anthropic providers can [discover and synchronize verified native routes](../../tokevo-services/docs/reference/claude-native-models.md).

Context-window and compaction overrides, including the saved 80% threshold, apply only when Tokevo models are pinned. Otherwise compaction is left to Claude Code.

## What a routed session sets

Settings go into a private temporary `--settings` overlay, so global and project settings are preserved and concurrent bands do not rewrite a shared file. An explicit client `--settings` conflicts with the overlay and is rejected. Normal exit and spawn failure remove it; abrupt termination may leave private temporary files.

- **Authentication.** `ANTHROPIC_AUTH_TOKEN` is set and `ANTHROPIC_API_KEY` cleared. Competing Bedrock, Vertex, Foundry and OAuth selectors are cleared. Inherited OTLP signal-specific endpoints and headers cannot override the Tokevo exporter. Client telemetry is supplemental activity, not another billable request.
- **Model discovery.** `/model` is built from `{TOKEVO_BASE_URL}/v1/models`, with labels from the catalog's `display_name`. A tier is pinned only where a different model is configured for it. When discovery recognises none of the catalog's ids as Anthropic models it returns no rows, so those launches keep every tier and the custom model option pinned by name.
- **Request hints.** `CLAUDE_CODE_GATEWAY_HINT_HEADERS=1` makes Claude Code send `x-claude-code-request-class` (`main` or `subagent`) and `x-claude-code-prompt-id`, which a turn shares with its subagent calls. Subagent requests also carry `x-claude-code-agent-id`, `x-claude-code-agent-type` and `x-claude-code-prev-tool-durations`. The request body does not change. A value you set yourself is kept.
- **Tool search.** Claude Code turns tool search off when `ANTHROPIC_BASE_URL` is not Anthropic's, which resends every MCP tool definition on every turn. Tokevo sets `ENABLE_TOOL_SEARCH=true` when every model the session can send is a Claude model: an unpinned launch, or a pinned id that names Claude or Anthropic. Other pinned models, including those in orchestrator profiles, keep it off because their upstream may not accept deferred tools. The upstream must accept the `advanced-tool-use-2025-11-20` beta and `tool_reference` blocks. A value you set yourself (`false`, `auto`, `auto:N`) is kept.
- **Fast mode.** Against a non-Anthropic base URL, Claude Code offers `/fast` only while the Fable model variable names a model. On a discovered catalog Tokevo leaves that variable unset, because pointing it at another tier would run a different model under the Fast name. A Fable model the deployment serves is selected from `/model`. Launches that discovery does not cover alias it to the Opus tier.

`--native` strips this environment. Client features remain subject to what the routed model supports: tools, images, thinking and subscription features do not become available on every model.

## Saved preferences

These live in `~/.tokevo/config.json`, and `tokevo config show` reports them.

### Nonessential traffic

```bash
tokevo config set claude_disable_nonessential_traffic true    # opt in
tokevo config set claude_disable_nonessential_traffic false   # back to the default
```

When on, sessions start with `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`. That removes Claude Code's startup calls to Anthropic, and with them release notes, generated session titles, usage metrics, telemetry, error reports, feature flags, auto-update, the MCP registry, and feedback and transcript sharing. Gateway model discovery and the OTel export that feeds Insights still run. The default is off.

The setter needs a saved config: without one it asks you to run `tokevo auth`, and it leaves an unreadable file as it is. Environment logins (`TOKEVO_API_KEY` with `TOKEVO_BASE_URL`) do not read the saved file; export `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` (or `true`) in the launching shell instead. Any other value, including `0`, leaves the default.

`tokevo config claude` writes the current value into the shell profile that a plain `claude` reads, so rerun it after changing the setting.

A new login keeps `claude_timeout_ms`, `claude_disable_nonessential_traffic`, `claude_disable_experimental_betas` and `auto_compact_pct`.

### One-hour prompt cache

Claude Code caches its prompt for 5 minutes on an API key. Set `"claude_prompt_cache_1h": true` in the config file and routed launches write `promptCacheTtl: "1h"` for the main conversation and `subagentPromptCacheTtl: "5m"` for subagents.

It is off by default because a 1-hour write costs more (2x base input against 1.25x at Anthropic list price), so it pays off only for sessions that pause for more than 5 minutes between turns. Enable it only on a deployment whose core meters 1-hour cache writes separately. `CLAUDE_CODE_PROMPT_CACHE_TTL` and `CLAUDE_CODE_SUBAGENT_PROMPT_CACHE_TTL` take precedence. The setting applies to `tokevo launch claude` only, and a fresh-credential `tokevo auth` turns it off again.

## Version pin

A launch reconciles the installed Claude Code with the version in the release manifest, or the built-in pin (`src/version.rs`), and reinstalls on a mismatch. `--claude-version <version>` or `TOKEVO_CLAUDE_VERSION` overrides the pin; `--no-pin-claude` or `TOKEVO_SKIP_CLAUDE_PIN=1` keeps the version you have. On Windows the native installer runs in Windows PowerShell with its own module path, including when Tokevo was started from PowerShell 7.

## Against a local stack

This works for Tokevo Lite and for the multi-container stack. You need Claude Code on `PATH`, the `tokevo` CLI, and a running stack with a priced model. [Onboarding](../../ee/docs/onboarding.md) saves the gateway origin and a key in `.tokevo-onboard/credentials.env`.

```bash
set -a; . .tokevo-onboard/credentials.env; set +a     # TOKEVO_BASE_URL + TOKEVO_API_KEY
tokevo status
curl -s -H "Authorization: Bearer $TOKEVO_API_KEY" "$TOKEVO_BASE_URL/v1/models" | jq -r '.data[].id'
tokevo launch claude --model <id> --no-pin-claude --check      # offline: prints the plan
tokevo launch claude --model <id> --no-pin-claude -- -p "Reply with the single word: ok" --max-turns 1
tokevo usage
```

`TOKEVO_BASE_URL` is the gateway origin. The pair is the whole login: when both are set the CLI ignores its config file. Drop everything from `--` for an interactive session. Usage is ingested asynchronously, so wait a few seconds before reading it. Even a one-word reply uses many tokens, because Claude Code sends its system prompt and tool definitions.

The `demo` preset answers with fixed synthetic text. It proves routing and metering but cannot reason or call tools, so register a real provider for real work. For the official DeepSeek provider, configure `https://api.deepseek.com/v1`: Tokevo sends Messages requests to `https://api.deepseek.com/anthropic/v1/messages` and OpenAI-format requests to the configured endpoint.

With `tokevo auth --api-url` instead of the environment pair, any `localhost` or `127.0.0.1` address is treated as the full local stack: a four-digit `8xxx` port is kept as the gateway, any other port becomes 8080, and the web app is assumed at 3001. Use the environment pair for any other layout.

### What leaves the machine

Inference goes to the gateway only. Two other calls are on by default:

| Caller | Destination | Switch it off |
|---|---|---|
| Claude Code | Startup traffic to Anthropic; no Tokevo key, no inference | `export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` |
| `tokevo` | Self-update check against the release source, which can install a newer release | `export TOKEVO_DISABLE_AUTO_UPDATE=1` |

### Without touching your own configuration

```bash
H=$(mktemp -d); chmod 700 "$H"
export HOME=$H XDG_CONFIG_HOME=$H/.config XDG_CACHE_HOME=$H/.cache
unset ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN ANTHROPIC_BASE_URL CLAUDE_CODE_OAUTH_TOKEN
```

Then load the credentials and launch as above. Keep `--no-pin-claude`: a throwaway home does not protect the global Claude Code install from the version pin. Delete `$H` afterwards. In your normal home, a launch also installs `~/.claude/skills/tokevo-cli`; pass `--no-install-skills` to skip it.

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `Select a Tokevo catalog model` | Noninteractive launch without `--model`; pass an id from `/v1/models` |
| `Tokevo API not reachable at ...`, then the launch hangs | Wrong `TOKEVO_BASE_URL` or the stack is down; the preflight only warns. Try `curl "$TOKEVO_BASE_URL/healthz"` |
| `Tokevo rejected the saved API key`, then repeated 401s | Revoked key or one from another stack; reload the credentials |
| `Model not found: <id>` | The id is not in the catalog; the launcher only warns about this |
| `Claude Code doesn't recognize the model ...` | The id is not an Anthropic one, so Claude Code guesses its context window; informational |
| Claude Code version changed after a launch | The version pin was enforced; add `--no-pin-claude` |

References: [Claude Code settings](https://code.claude.com/docs/en/settings), [monitoring](https://code.claude.com/docs/en/monitoring-usage).

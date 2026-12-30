# Launcher attribution

How a launch labels its requests and telemetry. Labels are declared by the caller: they identify a client in Analytics and are never evidence of a person, authorization or financial usage. The server side is in the [client telemetry contract](../../tokevo-services/docs/reference/client-telemetry.md).

## Client name and launch id

Each launcher sets `X-Client-Name` through its client's documented custom-header configuration, and uses the same label for any OTLP export. Other headers are preserved. A case variant of an attribution header is replaced, not duplicated.

Copilot is the exception: its custom-provider environment has no inference-header setting, so its OTLP exports are labelled but its inference stays unattributed. Metered totals still include those requests.

Each launch also sends a per-process `X-Tokevo-Launch-Id`. Launchers write agent configuration files only when the content changes, so a relaunch with the same inputs does not wake a file watcher:

| Client | Launch id in its configuration |
|---|---|
| Oh My Pi | The registry holds the reference `_TOKEVO_LAUNCH_ID` and the launcher sets that variable. A native `omp` start sends the bare name, which the server does not admit, so those requests carry no launch id. |
| Codex App, Cowork, Droid, Pi | The literal id, so their files change on every launch. The app and Cowork have no environment path, Droid does not document variable expansion in `extraHeaders`, and Pi's `$VAR` templates fail when the variable is unset. |
| DeepSeek Harness | A `--patch` overlay in a temporary directory, so a native `dsh` start sends no launch id. |

## Tags and capture opt-out

Shared builders (`src/launch/telemetry.rs`) add the launch's tags and capture mode wherever the client name goes:

| Where | Format |
|---|---|
| Inference headers (Claude `ANTHROPIC_CUSTOM_HEADERS`, Jan `JAN_CUSTOM_HEADERS`, Codex CLI/App `http_headers`, Cowork `inferenceCustomHeaders`, Droid `extraHeaders`, OpenCode/Pi/OMP/DeepSeek Harness provider headers) | `X-Tokevo-Tag: a,b` and `X-Tokevo-Capture: off\|metadata` |
| OTLP header env (`OTEL_EXPORTER_OTLP_HEADERS`) | `X-Tokevo-Tag=a%2Cb` (commas percent-encoded, as the SDKs URL-decode values), `X-Tokevo-Capture=off` |
| OTLP header maps (Cowork `otlpHeaders`, Codex App `otel.*.headers`) | `X-Tokevo-Tag: a,b` |
| `OTEL_RESOURCE_ATTRIBUTES` | `tokevo.tags=a;b` after `tokevo.launch.id` |
| Cowork `otlpResourceAttributes` | `tokevo.tags=a;b` (Claude Desktop omits an OTLP header whose value contains a comma) |

The tag header is sent only with at least one tag, the capture header only when a mode was chosen. The [launch reference](launch-command.md#tags-and-data-capture) covers the flags, their precedence and the normalisation rule. Both header names are Tokevo-owned: a value an earlier launch wrote into a client file is replaced or removed.

Inside [`tokevo run`](run-command.md) the launchers of Claude Code, Codex CLI, OpenCode and DeepSeek Harness also send `X-Tokevo-Run-Id`, read from `TOKEVO_RUN_ID`. The others keep their headers in files that outlive a run, or cannot send any.

`tokevo orchestrate` merges the tags next to `X-Tokevo-Run-Id` and keeps a profile's own `X-Tokevo-Tag` when the run has none.

DeepSeek Harness forwards its provider headers. Whether OpenCode, Pi and Oh My Pi do is unverified; where those clients export OTLP, the tags also reach the server on the resource attribute and exporter headers.

## Claude sessions

Routed Claude sessions carry these labels in the private per-run overlay described in [Claude Code](claude-code.md#what-a-routed-session-sets). Native mode (`--native`) keeps the client's configuration files but clears inherited Tokevo-managed routing, authentication and `ANTHROPIC_CUSTOM_HEADERS` variables, including values you set under those names.

A literal standalone `--settings` token in a prompt is ambiguous with the reserved client option; pass such prompt text on stdin.

References: [Claude environment](https://code.claude.com/docs/en/env-vars), [Claude settings precedence](https://code.claude.com/docs/en/settings#settings-precedence), [Droid BYOK](https://docs.factory.ai/model-independence/byok), [Harness provider contract](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/llm/llm-pi-ai/README.md).

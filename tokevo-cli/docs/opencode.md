# OpenCode through Tokevo

Run `tokevo launch opencode --model <catalog-id>`; use `--` before client arguments, for example `-- run "summarize this repository"` or `-- --continue`. When OpenCode is missing, the launcher installs the pinned npm release, `opencode-ai@1.19.5` (`src/launch/adapter.rs`); an existing install is never changed.

The runtime `OPENCODE_CONFIG_CONTENT` overlay adds the `tokevo` provider, the Chat Completions base URL and a `TOKEVO_API_KEY` environment reference. Both `model` and `small_model` select the requested model, so auxiliary summaries do not use a different provider. Existing inline configuration is merged and may contain comments and trailing commas. Invalid syntax, non-object configuration or an empty model fails before launch. No project or global config file is written.

Project JSON/JSONC, plugins, MCP, permissions and session storage behave as usual. Agent-specific model overrides and managed policy still apply; inference sent elsewhere is outside Tokevo metering. Image and tool support depends on the model and router.

With a resolved telemetry identity, the overlay turns on `experimental.openTelemetry` and the launcher exports OpenCode's spans (http/protobuf, traces only) to the user's OTLP endpoint. Generic OTEL variables alone do not add an exporter.

Reference: [OpenCode configuration precedence](https://opencode.ai/docs/config/).

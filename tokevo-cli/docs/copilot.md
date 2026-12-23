# Copilot CLI through Tokevo

`tokevo launch copilot --model <catalog-id>` starts GitHub Copilot CLI on Tokevo's Responses API. When Copilot is missing, the launcher installs `@github/copilot@1.0.108`, the pinned release in `src/launch/adapter.rs`; an existing install is never changed. For headless use: `tokevo launch copilot --model <catalog-id> -- -p "explain this repository"`.

The launcher sets `COPILOT_PROVIDER_BASE_URL`, `COPILOT_PROVIDER_API_KEY`, `COPILOT_PROVIDER_TYPE=openai`, `COPILOT_PROVIDER_WIRE_API=responses` and `COPILOT_MODEL`. Existing GitHub authentication stays available for repository tools and GitHub-hosted features. Client permissions, MCP, plugins and session storage are unchanged. Claude-only launcher switches fail instead of being ignored.

When a Tokevo user identity is available, Copilot's OTLP traces and metrics exporter is enabled with Tokevo authentication and competing exporter settings are cleared. Message content (`OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT`) is captured only while the organization's Insights prompt-summaries switch is on. A missing identity is resolved through `/auth/me` and cached only when the saved API key and server still match the request. If that fails, client export is off and server metering continues.

References: [custom providers](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/use-byok-models), [CLI and OTLP reference](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference).

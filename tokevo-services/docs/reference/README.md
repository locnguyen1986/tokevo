# Reference

What each part of the backend does and how to configure it. For the reasons behind the design, read
[the architecture documents](../architecture/overview.md); for the rules, read [AGENTS.md](../../AGENTS.md).

## API, settings and infrastructure

| File | What it covers |
|---|---|
| [api.md](api.md) | Every route family of the gateway, core and auth, and who may call it |
| [env.md](env.md) | How settings work and the ones that need explaining |
| [generated-environment.md](generated-environment.md) | Every environment variable, generated from the code. Do not edit by hand |
| [configuration-contract.md](configuration-contract.md) | How settings are named, owned and validated |
| [infra.md](infra.md) | Compose files, ports, profiles, database schemas |
| [platform-status.md](platform-status.md) | The status page and the public status endpoint |
| [operator-incident-controls.md](operator-incident-controls.md) | What on-call can change during an incident, and how |

## Models and inference

| File | What it covers |
|---|---|
| [models.md](models.md) | Providers, models, offerings, prices, sync, routing and forwarding |
| [remote-llm-provider.md](remote-llm-provider.md) | Self-hosted inference as a provider, and running the stack against one |
| [connected-computers.md](connected-computers.md) | A computer that Tokevo cannot reach serves its local models |
| [claude-native-models.md](claude-native-models.md) | Letting Claude Code choose its own model |
| [claude-pool-operations.md](claude-pool-operations.md) | Operating the shared Claude credential pool |
| [byok.md](byok.md) | Organizations that bring their own provider key |
| [stream-lifetime.md](stream-lifetime.md) | Timeouts, client disconnects and reservation length |
| [media.md](media.md) | Files, storage and the Images API |
| [voice.md](voice.md) | Transcription, speech and Realtime |
| [web-search.md](web-search.md) | Web search and fetch |

## Usage, cost and value

| File | What it covers |
|---|---|
| [usage-metering.md](usage-metering.md) | Token capture, limits, pricing, rollups and analytics |
| [usage-partitioning.md](usage-partitioning.md) | Monthly partitions, retention and replay protection |
| [usage-reports.md](usage-reports.md) | The monthly report an organization downloads |
| [usage-metrics.md](usage-metrics.md) | An organization's usage for Prometheus and Grafana |
| [budget-webhooks.md](budget-webhooks.md) | Budget alerts sent to a webhook |
| [tags.md](tags.md) | Request tags |
| [workload-class.md](workload-class.md) | The kind-of-work label |
| [value-outcomes.md](value-outcomes.md) | Reporting outcomes and the Value view |
| [token-economics.md](token-economics.md) | Runs, verified outcomes, GitHub evidence and workload comparisons |
| [focus-export.md](focus-export.md) | The FOCUS export: in the source, not a verified feature |

## Insights and client telemetry

| File | What it covers |
|---|---|
| [client-telemetry.md](client-telemetry.md) | What coding tools report, its bounds and retention |
| [insights-data-model.md](insights-data-model.md) | Sessions, the join to usage, and every Insights formula |
| [insights-mcp.md](insights-mcp.md) | The Insights MCP server |
| [mcp-observability.md](mcp-observability.md) | MCP activity, metrics and logs |

## Organizations, access and data

| File | What it covers |
|---|---|
| [agents.md](agents.md) | Agents (service accounts) and their keys |
| [connected-applications.md](connected-applications.md) | Applications that use Tokevo accounts |
| [enterprise-sso.md](enterprise-sso.md) | An organization's own identity provider |
| [organization-domains.md](organization-domains.md) | Verified domains |
| [session-security.md](session-security.md) | Browser sign-in state and local sessions |
| [guardrails.md](guardrails.md) | Screening and masking policies |
| [prompts.md](prompts.md) | Versioned prompts that applications read by name |
| [data-capture.md](data-capture.md) | Recording and exporting requests |

## Billing

[Switching it on](../../../docs/deployment.md#billing) takes one command. Start with [the billing guide](../../../ee/docs/billing.md), then:

- [activation runbook](../../../ee/docs/billing-activation-runbook.md);
- [customer-visible cost and generation reads](../../../ee/docs/billing-parity-surfaces.md);
- [settlement alerts](../../../ee/docs/billing-settlement-observability.md).

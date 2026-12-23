# Backend architecture

How the backend works inside. Start with the [architecture document](../../../docs/architecture.md) for the whole system, then [overview.md](./overview.md) for the request path through the code. After that, open only the file your task needs.

| File | What it covers |
|---|---|
| [overview.md](./overview.md) | Services, request lifecycle, inference paths, code structure in core |
| [microservices.md](./microservices.md) | Service boundaries, internal APIs, billing's surfaces, settlement, the usage-maintenance window |
| [auth.md](./auth.md) | Sign-in methods, API keys, account suspension, the gateway's delegation token |
| [auth-single-source-of-truth.md](./auth-single-source-of-truth.md) | Who reads and writes access data; the membership outbox |
| [rbac.md](./rbac.md) | Scopes, roles, the permission catalog, the owner floor, operational checks |
| [url-pattern.md](./url-pattern.md) | Route registration, route policy fields, key classes, billing subject, the frozen API |
| [middleware.md](./middleware.md) | The gateway and core middleware chains |
| [gateway-runtime.md](./gateway-runtime.md) | Traffic limits, timeouts, readiness, runtime settings, signing keys |
| [data-model.md](./data-model.md) | Schemas, tables, migration and GORM conventions |
| [analytics.md](./analytics.md) | Rules behind usage analytics and agent attribution |
| [usage-budgets.md](./usage-budgets.md) | Budget scopes, periods, enforcement, alerts and resets |
| [cli-credentials-and-capacity.md](./cli-credentials-and-capacity.md) | CLI keys per organization; shared capacity across servers and keys |
| [organization-invitations.md](./organization-invitations.md) | Invitation delivery, acceptance and recovery |

## Related

- Rules for changes: [AGENTS.md](../../AGENTS.md)
- Routes, settings and features: [reference](../reference/README.md)
- Decisions: [decision records](../../../docs/adr/README.md) and, for billing, [ee/docs/adr](../../../ee/docs/adr/0001-credit-authorization-protocol.md)
- Billing: [billing reference](../../../ee/docs/billing.md), including deposits, refunds and disputes, the [billing subject](../../../ee/docs/billing-subject-contract.md) and the [status contract](../../../ee/docs/billing-internal-status-contract.md)

# ADR-0015 — Any request can fall back to another model

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** Extends [ADR-0005](0005-virtual-models-fallback.md), which still governs what one fallback may do
> **Related:** [ADR-0009](0009-forward-requests-unchanged.md) · [models.md](../../tokevo-services/docs/reference/models.md#fallback)

## Context

ADR-0005 gave virtual models a fallback, on the Messages API only. Chat Completions and Responses took the first candidate and stopped. `tokevo/auto` had a list of candidates and used one. A developer who wanted a backup for one request needed an administrator to create a virtual model first.

## Decision

Every generating request on Messages, Chat Completions and Responses runs through one loop (`handlers/inference/modelroute`). It holds the models that may serve the request, in order:

| The request names | Models tried | Who decides |
|---|---|---|
| A virtual model | Its chain, up to `max_attempts` | Platform administrator |
| `tokevo/auto` | The routed model, then up to two alternates from the same candidate walk | Routing policy |
| A catalog model, with `X-Tokevo-Fallback-Models` | That model, then up to four from the header | Caller |
| A catalog model, without the header | That model only | — |

The rules of ADR-0005 on when to fall back, admission, price, records and headers apply to each attempt without change.

The caller's list is a header because the body belongs to the provider ([ADR-0009](0009-forward-requests-unchanged.md)). Core reads the header and never forwards it.

## Invariants

1. A request that names a catalog model and sends no header MUST reach exactly one model.
2. The header MUST NOT change a virtual model's chain or a routing policy's choice.
3. Each attempt MUST pass the admission, limits, access and price checks of a direct request for that model. The header MUST NOT give access to a model the caller could not name.
4. An unknown requested model MUST answer 404, whatever the header names.
5. A request that continues a conversation the provider holds (`previous_response_id`, `conversation`), and `count_tokens`, MUST NOT fall back.
6. An alternate for `tokevo/auto` MUST pass the same access policy, context window and availability checks as the first choice.
7. A routing report MUST count a request once, under the model that answered.

## Consequences

- One failure of a provider no longer stops an agent, on any of the three APIs.
- A fallback can cost more or less than the model that was asked for. The response names the model that served.
- A slow failure adds its whole wait before the next model starts.
- A failure inside a started stream still reaches the client.

## Alternatives considered

- **A `models` list in the body**, as some routers do. Rejected: the body would no longer be what the provider's API defines.
- **Fallback for every request by default.** Rejected: a caller that names a model expects that model, and its price.
- **More alternates for `tokevo/auto`.** Rejected for now: two cover a provider outage, and each adds waiting time.

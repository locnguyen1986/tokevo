# ADR-0013 — Labels and captured content are never evidence for money or access

> **Status:** IMPLEMENTED
> **Date:** 2026-12-23 (recorded from the code and documentation; the decision is older)
> **Supersedes / Superseded by:** —
> **Related:** [Data capture](../../tokevo-services/docs/reference/data-capture.md) · [Tags](../../tokevo-services/docs/reference/tags.md) · [Client telemetry](../../tokevo-services/docs/reference/client-telemetry.md) · [Guardrails](../../tokevo-services/docs/reference/guardrails.md)

## Context

Clients send tags, tool names and telemetry. Tokevo can store prompts and guardrail events. All of it is useful for reports and all of it can be forged, sampled or missing.

## Decision

Only the authenticated key, its organization and the metered usage record decide access and money. Everything else describes. There is one narrow exception: a tag budget on an agent's own key can lower what that agent may spend.

## Invariants

1. No header or tag MUST grant access, choose a price or select a guardrail policy.
2. A tag budget MUST only reduce what the agent may already spend.
3. Cost MUST be read from the usage record, never from captured content or telemetry.
4. Failure to capture or label MUST NOT change what a request costs.

## Consequences

- Reports can be joined with labels, and must say when a label is missing.
- Capture and telemetry can be turned off or lose data without touching bills.

## Alternatives considered

- **Charging from client telemetry.** Rejected: the client controls it.
- **Choosing a guardrail by header.** Rejected: a caller could pick the weakest one.

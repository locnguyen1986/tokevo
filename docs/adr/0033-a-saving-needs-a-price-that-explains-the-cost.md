# ADR-0033 — A saving needs a price that explains the cost

> **Status:** IMPLEMENTED
> **Date:** 2026-12-27
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0032](0032-failed-work-is-part-of-the-cost-of-a-result.md) · [usage metering](../../tokevo-services/docs/reference/usage-metering.md#cache-savings)

## Context

People ask what prompt caching saves. The older `cache_savings_usd` counted reads only and used today's price, so it ignored that some providers charge more for a cache write, and a price change rewrote the past. `token_usage` stores what a request cost and the name of its price version, not the price.

## Decision

1. The saving is what cache reads would have cost more as new input, less what cache writes cost extra. It can be negative, and is then shown as negative.
2. A price is used only if it gives the recorded cost of the same requests, to within 0.5%. Current, earlier and organization prices are tried.
3. Spend that no price explains is left out of the saving, and the size of that spend is shown beside it.
4. A tool is marked for hardly using the cache only when its model has a cheaper cached price.

## Consequences

- An old window keeps its figures when a price changes.
- Requests charged at the fallback estimate never have a saving.
- A new price stored for every request would make this simpler, and would add a column to the largest table. It is not needed while the check finds the price.

## Alternatives considered

- **Today's price for every request.** Rejected: it changes the past and hides the change.
- **Show reads only.** Rejected: a tool that writes a cache and never reads it would look free.
- **Guess a usual discount for a provider.** Rejected: the figure could not be checked against a cost.

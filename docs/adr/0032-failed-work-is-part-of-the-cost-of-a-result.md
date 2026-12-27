# ADR-0032 — Failed work is part of the cost of a result

> **Status:** IMPLEMENTED
> **Date:** 2026-12-27
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0004](0004-github-economic-evidence.md) · [ADR-0013](0013-labels-are-not-evidence.md) · [ADR-0028](0028-projects-are-names-for-tags-and-keys.md) · [value outcomes](../../tokevo-services/docs/reference/value-outcomes.md#cost-per-result)

## Context

People ask what a merged pull request costs. The Value view had two answers and neither was right. Spend per outcome divided the whole bill by every outcome, so unrelated chat raised it. Cost per outcome averaged the attributed cost over all outcomes, so a rejected pull request counted as a result and lowered it.

## Decision

1. The cost of a result is the cost of linked work divided by the results that stand. Rejected and reverted outcomes, and failed runs without an outcome, are in the cost and not in the count.
2. Only outcomes linked by executions or runs are read. A time window is not evidence of which requests did the work.
3. A result that nobody checked is not called accepted. There are two figures, one for accepted results and one that includes reported ones, and the console says which it shows.
4. Pending outcomes are in neither the cost nor the count.
5. Without a result there is no figure. It is null, never zero.
6. Nothing is stored. The figures are read from outcomes, runs and usage already recorded.

## Consequences

- A team that retries a lot, or reverts a lot, sees that in the price of each result.
- Requests that nobody linked are not in the figure. `attributed_share` says how much of the spend is linked.
- A failed run counts only if the tool ended it as failed. Work that a tool abandoned without saying so is not seen.
- Failed runs have no kind, workload class or reporting team here, so they are only in the total.
- Tokevo does not estimate hours saved and does not rank people by tokens. Neither can be read from usage.

## Alternatives considered

- **Divide the whole bill by the results.** Kept as spend per outcome, but rejected as the cost of a result: most requests have nothing to do with a pull request.
- **Leave failed work out.** Rejected: it makes the tool that fails most look cheapest.
- **Count every reported outcome as accepted.** Rejected by [ADR-0013](0013-labels-are-not-evidence.md): a report is a claim.

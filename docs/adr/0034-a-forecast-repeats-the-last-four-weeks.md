# ADR-0034 — A forecast repeats the last four weeks

> **Status:** IMPLEMENTED
> **Date:** 2026-12-27
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0028](0028-projects-are-names-for-tags-and-keys.md) · [ADR-0033](0033-a-saving-needs-a-price-that-explains-the-cost.md) · [usage metering](../../tokevo-services/docs/reference/usage-metering.md#forecast-and-unusual-days)

## Context

People ask what the month will cost before the bill arrives, and want to hear about a jump in spending the same day. AI spending follows the work week, so dividing the month so far by its days is wrong on most days.

## Decision

1. The forecast is the month so far plus, for each day left, the average of the same weekday in the last 28 days. Anyone can check it by hand.
2. The range is what the cheapest and the dearest of those weeks would give. It is not called a confidence interval.
3. Fewer than seven complete days give no forecast.
4. An unusual day costs over $5 and over three times the median of the days before it. The median keeps one dear day from hiding the next.
5. The email is off until an administrator turns it on, goes out at most once for each day, and has no figures.
6. Neither a forecast nor an unusual day stops a request. Limits do that.

## Consequences

- New work that starts tomorrow is not in the forecast. It follows within a few weeks.
- A slow rise is not an unusual day. The weekly summary shows it.
- Nothing new is stored but the setting and which emails went out.

## Alternatives considered

- **A statistical or trained model.** Rejected: four weeks of data do not support one, and nobody could explain its answer.
- **Month so far divided by days, times the days of the month.** Rejected: it is far off after a weekend.
- **A threshold that each organization sets.** Rejected for now: a [budget](../../tokevo-services/docs/architecture/usage-budgets.md) already does that.

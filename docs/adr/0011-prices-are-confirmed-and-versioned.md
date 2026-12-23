# ADR-0011 — Prices are exact, confirmed by a person and versioned

> **Status:** IMPLEMENTED
> **Date:** 2026-12-23 (recorded from the code and documentation; the decision is older)
> **Supersedes / Superseded by:** —
> **Related:** [Models and prices](../../tokevo-services/docs/reference/models.md) · [Usage](../../tokevo-services/docs/reference/usage-metering.md)

## Context

Costs, limits and charges all depend on a price. A wrong or missing price does not fail loudly: it reports free usage. Prices also change while requests are running.

## Decision

Models, providers and prices are data, not code. A person confirms every price; one found in a provider's list or a public list is only a suggestion. Prices are kept as versions, so past usage keeps the price it was charged. The price source is a setting: `legacy` reads the price on the provider's model, `offerings` reads versioned prices per offering, and `shadow` serves `legacy` while counting differences.

## Invariants

1. Money MUST be a decimal string or a scaled integer, never a float.
2. A suggested price MUST NOT be saved or charged before someone confirms it.
3. A finished request's price MUST NOT change when a price is edited.
4. The setup page MUST NOT save a model without a price; free is an explicit `0`.

## Consequences

- Setup needs one more look at the numbers, on purpose.
- Two price sources exist until every deployment uses `offerings`.

## Alternatives considered

- **Prices compiled into the program.** Rejected: they would be out of date between releases.
- **Applying a public list automatically.** Rejected: contract prices differ, and an outside change would alter bills.

# ADR-0035 — The FOCUS export splits a cost only at a known price

> **Status:** IMPLEMENTED
> **Date:** 2026-12-27
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0033](0033-a-saving-needs-a-price-that-explains-the-cost.md) · [FOCUS export](../../tokevo-services/docs/reference/focus-export.md)

## Context

FinOps teams read bills in [FOCUS](https://focus.finops.org). Version 1.5 bills AI models with one row for each kind of token, and wants one unit price for each price ID. Tokevo stores the cost of a request, not of its input, cache and output. The export had one row per model and divided the cost by all tokens, so its "unit price" changed with the mix of tokens and was nobody's price.

## Decision

1. The export follows FOCUS 1.5 and has a row a day for input, cache read, cache write and output tokens.
2. A cost is split only when a known price explains it to a millionth of a dollar for each request. The rest is one row at its recorded cost, with the US dollar as its pricing unit.
3. The billed costs add up to the recorded cost. A rounding difference goes to the largest row.
4. The price is part of the price ID, so a changed price is a new ID and the SKU stays the same.
5. A request served with an organization's own provider key names the provider as the issuer of the invoice.
6. Request tags are exported. No person is, and the column for one is empty.

## Consequences

- The export reads request records, not the daily sums, so it covers up to 92 days at a time.
- The columns `ProviderName`, `PublisherName`, `PricingCurrency`, `Region*` and the old `x_` columns but `x_RequestCount` are gone. FOCUS removed the first two.
- Costs are usage costs. The export does not replace an invoice.

## Alternatives considered

- **Stay on 1.2.** Rejected: it has no way to say which tokens a row bills.
- **Split every cost in proportion to today's price.** Rejected: it states prices that were not used.
- **Store the parts of each cost.** Rejected for now: it adds columns to every request, and past requests would still not have them.

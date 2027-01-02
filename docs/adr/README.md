# Architecture decision records

One record per decision that later work must respect. The [architecture document](../architecture.md) shows how they fit together.

| ADR | Decision | Status |
|---|---|---|
| [0001](../../ee/docs/adr/0001-credit-authorization-protocol.md) | Hold credit before contacting a provider, and what happens when each step fails | IMPLEMENTED, frozen |
| [0002](../../ee/docs/adr/0002-attempt-admission-settlement.md) | How an attempt is admitted, tracked and settled | IMPLEMENTED, frozen |
| [0003](../../ee/docs/adr/0003-ledger-grants-debt.md) | Ledger, grants, debt and refund equations | IMPLEMENTED except two operations, frozen |
| [0004](0004-github-economic-evidence.md) | Read GitHub evidence to relate cost to accepted work | IMPLEMENTED, off by default |
| [0005](0005-virtual-models-fallback.md) | Virtual models that fall back inside one request | IMPLEMENTED, extended by 0015 |
| [0006](../../ee/docs/adr/0006-multi-provider-billing.md) | More than one payment provider | ACCEPTED, implemented |
| [0007](0007-two-editions-one-codebase.md) | Two editions, one codebase | SUPERSEDED by 0014 |
| [0008](0008-separate-services-by-trust.md) | Separate services by trust and ownership | IMPLEMENTED |
| [0009](0009-forward-requests-unchanged.md) | Forward requests unchanged in the caller's API format | IMPLEMENTED |
| [0010](0010-one-access-store-and-a-platform-wall.md) | One access store, with a wall between platform and organizations | IMPLEMENTED |
| [0011](0011-prices-are-confirmed-and-versioned.md) | Prices are exact, confirmed by a person and versioned | IMPLEMENTED |
| [0012](0012-one-command-setup.md) | One command to a working system, for people and agents | IMPLEMENTED |
| [0013](0013-labels-are-not-evidence.md) | Labels and captured content are never evidence for money or access | IMPLEMENTED |
| [0014](0014-billing-is-a-switch.md) | One product; billing is a switch on it, and the multi-container stack is for large installs | IMPLEMENTED |
| [0015](0015-fallback-for-any-request.md) | Any request can fall back to another model, on all three text APIs | IMPLEMENTED |
| [0016](0016-routing-rules.md) | Routing rules are data, and are tried before they decide | IMPLEMENTED |
| [0017](0017-escalate-on-tool-failures.md) | A stuck turn moves up a tier, within limits | IMPLEMENTED |
| [0018](0018-tool-call-rules.md) | Tool calls are screened in the answer, never run or rewritten | IMPLEMENTED |
| [0019](0019-evals-are-ordinary-requests.md) | Evaluations are ordinary requests, and their scores only advise | IMPLEMENTED |
| [0020](0020-connected-computers.md) | A computer lends its model by calling out, and an administrator lets it in | IMPLEMENTED |
| [0021](0021-routing-suggestions.md) | The router suggests changes to its policy, and an administrator makes them | IMPLEMENTED |
| [0022](0022-fusion-models.md) | A fusion model is several ordinary requests and a judge | IMPLEMENTED |
| [0023](0023-prompt-registry.md) | An application fetches its prompt by name, and Tokevo does not insert it | IMPLEMENTED |
| [0024](0024-api-keys-limited-by-address.md) | An API key can name the addresses it may be used from, and auth checks it | IMPLEMENTED |
| [0025](0025-metrics-per-organization.md) | An organization's metrics are pulled in the Prometheus format, from usage already recorded | IMPLEMENTED |
| [0026](0026-an-administrators-invitation-creates-the-account.md) | A platform administrator's invitation creates the account | IMPLEMENTED |
| [0027](0027-model-keys-do-not-administer.md) | An inference key calls models and never administers | IMPLEMENTED |
| [0028](0028-projects-are-names-for-tags-and-keys.md) | A project is a name for some tags and keys, and its cost is read from usage already recorded | IMPLEMENTED |
| [0029](0029-import-from-langfuse-as-history.md) | Calls imported from Langfuse are history, and the key lives only in memory | IMPLEMENTED |
| [0030](0030-authenticator-codes.md) | An authenticator code confirms a password that Tokevo checks | IMPLEMENTED |
| [0031](0031-one-confirmation-sets-up-the-rest.md) | One confirmation sets up the models and what depends on them | IMPLEMENTED |
| [0032](0032-failed-work-is-part-of-the-cost-of-a-result.md) | Failed work is part of the cost of a result, and an unchecked result is not called accepted | IMPLEMENTED |
| [0033](0033-a-saving-needs-a-price-that-explains-the-cost.md) | A cache saving needs a price that explains the recorded cost, and counts what writing the cache cost | IMPLEMENTED |
| [0034](0034-a-forecast-repeats-the-last-four-weeks.md) | A forecast repeats the weekdays of the last four weeks, and an unusual day is a notice, not a limit | IMPLEMENTED |
| [0035](0035-the-focus-export-splits-a-cost-only-at-a-known-price.md) | The FOCUS export has a row for each kind of token, and splits a cost only at a price that explains it | IMPLEMENTED |
| [0036](0036-a-command-name-is-added-never-replaced.md) | A deployment's own command name is added next to `tokevo`, never in its place | IMPLEMENTED |
| [0037](0037-insights-opens-with-the-week.md) | Insights opens with the last full week, and its costs need no Insights feature | IMPLEMENTED |
| [0038](0038-a-factory-run-has-one-budget.md) | A software factory runs under one budget and one cost, without a plugin | IMPLEMENTED |
| [0039](0039-captured-calls-go-to-langfuse-as-a-copy.md) | Captured calls go to Langfuse as a copy, each of them once | IMPLEMENTED |
| [0040](0040-capture-rules-only-record-less.md) | Capture rules can only record less | IMPLEMENTED |

Billing decisions live in [`ee/docs/adr/`](../../ee/docs/adr); numbers are shared. The billing code is checked against ADR-0001 to
ADR-0003 through [`services/contract/billingcontract/`](../../tokevo-services/services/contract/billingcontract/).

## Convention

- **File:** `NNNN-kebab-case-title.md`. Take the next number and never reuse or renumber one.
- **Status:** `PROPOSED`, `IMPLEMENTED` (the code follows it, but the maintainers have not separately ratified it), `ACCEPTED` (ratified by the maintainers), `SUPERSEDED by ADR-NNNN` or `REJECTED`.
- **Changing a decision:** write a new ADR and mark the old one superseded. Clarifications and status updates are fine in place.
- **Wording:** `MUST`, `MUST NOT`, `SHOULD` and `MAY` as in RFC 2119. Rules that code or tests cite carry a stable id.
- **Scope:** say what must be true. Table layouts, intervals and tuning belong in code and reference documents.

## Template

```markdown
# ADR-NNNN — <Title>

> **Status:** PROPOSED
> **Date:** YYYY-MM-DD
> **Supersedes / Superseded by:** —
> **Related:** <links>

## Context
Why a decision is needed.

## Decision
What we do, stated so that code can be checked against it.

## Invariants
Numbered and individually testable.

## Consequences
What becomes easy, what becomes hard, and what is ruled out.

## Alternatives considered
Each with the reason it was rejected.
```

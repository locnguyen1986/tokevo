# Billing and multi-container documentation

Setup of the full Tokevo stack, and the reference and runbooks for prepaid billing. The billing service's own rules are in its [agent guide](../services/billing/AGENTS.md).

## Start here

| Document | Use it to |
|---|---|
| [Onboarding](onboarding.md) | Bring up the multi-container stack locally, register a provider and prove one metered request |
| [Billing reference](billing.md) | Look up a variable, a metric, an error code or where a transaction is |

## Runbooks

| Document | Use it to |
|---|---|
| [Billing activation](billing-activation-runbook.md) | Turn billing on, step by step, and recover the billing database |
| [Airwallex setup](airwallex-setup-runbook.md) | Register Airwallex as a second payment provider |
| [Signals and alerts](billing-settlement-observability.md) | Set alerts for settlement and deposits, and act on them, including recovery after settlement failures |

## Contracts

| Document | Holds |
|---|---|
| [Billing subject and execution identity](billing-subject-contract.md) | Rules BS-n, PP-n, PB-n and EX-n |
| [Internal billing status](billing-internal-status-contract.md) | The read core makes before it admits a request |
| [What customers see](billing-parity-surfaces.md) | `usage.cost`, `/v1/generation`, balance, purchase and quote review |

## Decisions

- [ADR-0001: credit authorization protocol](adr/0001-credit-authorization-protocol.md) (AZ-n)
- [ADR-0002: attempt, admission and settlement](adr/0002-attempt-admission-settlement.md) (AT-n)
- [ADR-0003: ledger, grants and debt](adr/0003-ledger-grants-debt.md) (LG-n)
- [ADR-0006: multi-provider billing](adr/0006-multi-provider-billing.md) (MP-n)

The other decisions are in [docs/adr](../../docs/adr/README.md).

# ADR-0007 — Two editions, one codebase

> **Status:** SUPERSEDED
> **Date:** 2026-12-23 (recorded from the code and documentation; the decision is older)
> **Supersedes / Superseded by:** Superseded by [ADR-0014](0014-billing-is-a-switch.md)
> **Related:** [Architecture](../architecture.md#6-deployment) · [ee/README.md](../../ee/README.md)

## Context

Most people want to try or run Tokevo for one team. Billing, single sign-on infrastructure and separately scaled services are useless to them and costly to run. A company selling prepaid access needs all of it.

## Decision

The repository root is Tokevo Lite: gateway, auth and core started by one launcher, with PostgreSQL as the only dependency and billing off. `ee/` adds the billing service and the multi-container stack. Both editions run the same gateway, auth and core programs; they differ in configuration and in what runs beside them. Both are MIT licensed.

## Invariants

1. Nothing outside `ee/` MUST import from `ee/`.
2. Lite MUST start without Redis, S3, Keycloak, mail or a payment provider.
3. The launcher MUST NOT contain business rules.
4. A feature that needs billing MUST be inert, not broken, when billing is absent.

## Consequences

- One fix reaches both editions.
- Core keeps its billing client and settlement jobs in Lite, where they do nothing.
- The wire types for billing live in the shared `contract` module, because core speaks them in both editions.

## Alternatives considered

- **A separate repository for the full version.** Rejected: shared services would drift.
- **Merging gateway, auth and core into one program for Lite.** Rejected: it would create a second architecture to test. Child processes keep every boundary the full version relies on.

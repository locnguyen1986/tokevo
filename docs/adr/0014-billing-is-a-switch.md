# ADR-0014 — Billing is a switch on one product

> **Status:** IMPLEMENTED
> **Date:** 2026-12-23
> **Supersedes / Superseded by:** Supersedes [ADR-0007](0007-two-editions-one-codebase.md)
> **Related:** [Architecture](../architecture.md#6-deployment) · [Deploying Tokevo](../deployment.md#billing) · [ee/README.md](../../ee/README.md)

## Context

ADR-0007 split Tokevo into two editions. Billing came only with the multi-container stack, so a team of ten that wanted prepaid credit had to run Redis and seven containers, and moving there from Lite meant a new installation. The choice had to be made before anyone knew whether they needed it.

## Decision

There is one way to run Tokevo: `tokevo up`, or the same launcher in a container. The billing service ships with it and is off. `tokevo up --billing` or `make billing` starts it as one more child process, on an existing install or a new one. The Compose stack in `ee/infra/docker` runs the same programs as separate containers, and is for installs that outgrow one machine.

When billing starts, core reports every organization billing has not heard of, so each one has a wallet before its next request.

## Invariants

1. Nothing outside `ee/` MUST import from `ee/`. The launcher starts the billing program; it does not link it.
2. With billing off, Lite MUST start with PostgreSQL alone, and features that need billing MUST be inert, not broken.
3. Switching billing on MUST NOT charge anyone: each wallet starts `DISABLED` until an administrator enforces it.
4. Billing MUST have its own database login, which cannot read another service's schema.
5. Switching billing on or off MUST NOT change the install's keys, organizations or usage.
6. The launcher MUST NOT contain business rules.

## Consequences

- A team starts small and adds prepaid credit later without moving.
- The download and the image carry one more program, used only by some installs.
- Billing in the launcher runs once. Running several copies needs the multi-container stack.

## Alternatives considered

- **Keep two editions.** Rejected: the choice came before the need, and the upgrade was a migration.
- **Billing always on.** Rejected: most installs would run and back up a ledger they never use.
- **Merging billing into core.** Rejected: the service that holds money must not be the one that contacts providers ([ADR-0008](0008-separate-services-by-trust.md)).

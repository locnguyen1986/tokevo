# ADR-0008 — Separate services by trust and ownership

> **Status:** IMPLEMENTED
> **Date:** 2026-12-23 (recorded from the code and documentation; the decision is older)
> **Supersedes / Superseded by:** —
> **Related:** [Service boundaries](../../tokevo-services/docs/architecture/microservices.md) · [Overview](../../tokevo-services/docs/architecture/overview.md)

## Context

One program would hold caller credentials, provider keys, roles and money together. A mistake in any handler could reach all of them. Long streaming connections also scale differently from database work.

## Decision

Four services, each with one kind of authority. The gateway is the only public API and has no database. Auth owns identity and access. Core owns models, forwarding and usage. Billing owns money. Each service with data has its own PostgreSQL schema and is its only writer. The gateway replaces the caller's credential with an Ed25519-signed token that lives 60 seconds and names the target service.

## Invariants

1. Core and billing MUST accept user traffic only with a valid gateway token for their own audience.
2. A caller's API key, cookie or session token MUST NOT be forwarded to core or billing.
3. A service MUST NOT read or write another service's schema.
4. The gateway MUST NOT use a database client.
5. A token's lifetime MUST NOT exceed 300 seconds.

## Consequences

- A leaked internal request is useful for at most a minute and at one service.
- Every authenticated request costs calls to auth before it reaches core.
- Changes that span services need a durable queue: core records membership changes in an outbox that is delivered to auth.

## Alternatives considered

- **Trusting headers set by the gateway.** Rejected: anything on the private network could forge them.
- **Forwarding the caller's key to core.** Rejected: every service would then need to store and check credentials.
- **A shared database schema.** Rejected: ownership could not be enforced.

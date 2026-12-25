# ADR-0027 — An inference key calls models and never administers

> **Status:** IMPLEMENTED
> **Date:** 2026-12-25
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0008](0008-separate-services-by-trust.md) · [url-pattern.md](../../tokevo-services/docs/architecture/url-pattern.md#key-class-keyclass)

## Context

An API key acts as the person who made it. The key class kept inference keys away from the management routes that declared one, and a route that declared none accepted every key. Most administration routes declared none, so what an inference key could do there depended on its owner's roles. An inference key is pasted into coding tools, scripts and CI, and the one `tokevo up` prints belongs to an administrator.

## Decision

An inference key cannot administer, whoever owns it. Administration needs a signed-in session or a management key.

- **The gateway applies it by default.** Every route under `/v1/admin`, and every route with platform scope, takes the management class without having to declare it. A new administration route is covered on the day it is added.
- **Auth applies it to its own routes:** invitation review, roles and assignments, service tokens, and agents.
- **The refusal is the existing one:** `403 inference_key_on_management_route`.

## Invariants

1. An inference key MUST be refused on every route under `/v1/admin` and on every platform-scope route, reads included.
2. An inference key MUST NOT read or change roles, service tokens, agents or invitation reviews in auth.
3. A management key still needs its owner's permission. The class MUST NOT grant anything.
4. An inference key MAY read what concerns its owner: identity, permissions, usage, limits and models.

## Consequences

- A script that administers Tokevo with an inference key stops working and needs a management key.
- An inference key can still create another inference key for its owner, as before.
- The browser suites that sign in with a key need a management key for the owner.

## Alternatives considered

- **Declare the class on each route.** Rejected: a route that forgets it is open, which is how the gap arose.
- **Refuse changes and allow reads.** Rejected: the reads include people, providers and every organization's requests.
- **Give the key of `tokevo up` to an account without roles.** Rejected: it protects one key, and people make others.

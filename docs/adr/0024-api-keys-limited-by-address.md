# ADR-0024 — An API key can name the addresses it may be used from, and auth checks it

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0008](0008-separate-services-by-trust.md) · [api.md](../../tokevo-services/docs/reference/api.md#allowed-addresses)

## Context

An API key works from anywhere until someone revokes it. A key that belongs to one server, and is then copied from a log or a laptop, can spend an organization's money from any network. The gateway already has an address list, but it covers every caller at once.

## Decision

A key may carry a list of at most 20 addresses and ranges. An empty list, which is the default, accepts any address. Auth compares the list with the caller's address at the one place where it accepts a key.

- **The gateway says who is calling.** It works out the address with the trusted-proxy rule it already uses for rate limits, and sends it to auth with each identity and permission question. It overwrites whatever the client put in the forwarding headers.
- **Telemetry upload follows the same list.** That path checks keys in core, so the gateway passes the address and core passes it on.
- **The refusal says why:** `403 ip_not_allowed`, with the address Tokevo saw. A wrong proxy setting is then easy to recognise.
- **The owner of a personal key, or whoever manages an agent, changes the list,** with a session or a management key.

## Invariants

1. A key with a list MUST be refused when the caller's address is unknown or cannot be read.
2. A forwarding header MUST count only when the direct peer is a trusted proxy.
3. An inference API key MUST NOT change the list of any key.
4. The list is an extra condition. It MUST NOT give a key any permission.

## Consequences

- A change applies to the next request. Telemetry upload is the exception: core keeps an answer for up to a minute.
- Behind a proxy that Tokevo has not been told about, every caller has the proxy's address. The page shows the address Tokevo sees, so the owner notices before saving.
- The answer tells a caller that the key exists. Someone who holds the whole key learns little from that.
- A key that is in use inside its range can still create a new key without a list, as before.

## Alternatives considered

- **Check in the gateway.** Rejected: the list would have to travel with the identity, and each new path that accepts a key would need its own check.
- **Answer 401, as for a revoked key.** Rejected: the owner would look for a wrong key and not for a wrong address.
- **One list for the whole organization.** Rejected for now: people work from changing addresses, and servers are what a list suits.

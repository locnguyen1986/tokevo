# ADR-0012 — One command to a working system, for people and agents

> **Status:** IMPLEMENTED
> **Date:** 2026-12-23 (recorded from the code and documentation; the decision is older)
> **Supersedes / Superseded by:** —
> **Related:** [Setup skill](../../.agents/skills/tokevo-setup/SKILL.md) · [Deployment](../deployment.md)

## Context

A router is useful only after a server, a database, an account, a provider, a price and a key exist. Doing that by hand takes many steps and needs answers an agent cannot guess.

## Decision

`tokevo up` downloads a release bundle with its own PostgreSQL, checks its SHA-256 against the release manifest, starts it on this machine, and proves one metered request with a demo provider. Every step prints JSON on request, asks nothing and is safe to repeat. People continue on the setup page. That page is the one place where the customer app manages platform data, because the person who installs Tokevo is usually its first user.

## Invariants

1. A setup command MUST be repeatable without duplicating or destroying anything.
2. Secrets MUST come from the environment or standard input, never from an argument.
3. A download whose checksum is missing or wrong MUST NOT run.
4. `tokevo up` MUST listen only on this machine unless told otherwise.
5. The setup page's provider step MUST require `admin.models.manage` at platform scope.

## Consequences

- The first start needs one download of about 100 MB.
- Demo answers are synthetic and must be described that way.
- Releases must publish the program and the bundles together.

## Alternatives considered

- **Docker only.** Rejected: many machines and agent sandboxes do not have it. It stays the way to run a server.
- **SQLite for Lite.** Rejected: partitions, row locks and JSON queries would need a second implementation.

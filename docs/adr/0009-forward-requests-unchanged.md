# ADR-0009 — Forward requests unchanged in the caller's API format

> **Status:** IMPLEMENTED
> **Date:** 2026-12-23 (recorded from the code and documentation; the decision is older)
> **Supersedes / Superseded by:** —
> **Related:** [Models and forwarding](../../tokevo-services/docs/reference/models.md) · [URL rules](../../tokevo-services/docs/architecture/url-pattern.md)

## Context

Providers add fields faster than a gateway can model them. A gateway that decodes and re-encodes a request drops what it does not know, breaks prompt caching and changes behaviour in ways users cannot see.

## Decision

Tokevo forwards the original bytes in the format the client used: Chat Completions, Messages or Responses. It does not translate between formats. It edits the body only to replace the model id with the provider's, to ask for usage in Chat Completions streams, and to mask content when the organization's guardrail policy says so. Token counts are read from the answer as it passes. Tool calls belong to the client. The three route families are frozen.

## Invariants

1. Every other byte of an inference request body MUST reach the provider unchanged.
2. Tokevo MUST NOT run a tool that a model asks for. `/v1/web_search` and `/v1/web_fetch` are separate calls that a client makes itself. A guardrail rule may stop an answer that asks for a tool ([ADR-0018](0018-tool-call-rules.md)); it never runs or edits the call.
3. Path, authentication, body shape and event names of a frozen route MUST NOT change.
4. A provider's error inside a supported response MUST reach the client in its own format.

## Consequences

- New provider features usually work on the day they appear.
- A model is available only through the formats its provider supports.
- Metering depends on usage the provider reports, so each format needs its own reader.

## Alternatives considered

- **One internal request format.** Rejected: it loses unknown fields and prompt-cache hits.
- **A server-side tool loop.** Rejected: it hides work and cost from the client, and Tokevo is a router.

# ADR-0023 — An application fetches its prompt by name, and Tokevo does not insert it

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0009](0009-forward-requests-unchanged.md) · [ADR-0013](0013-labels-are-not-evidence.md) · [prompts.md](../../tokevo-services/docs/reference/prompts.md)

## Context

A prompt that lives in an application's code changes only with a release. A bad change then stays until the next one, and nobody can see what a wording costs.

## Decision

An organization keeps its prompts in Tokevo, under a name. Each saved text is a numbered version that never changes, and one version is live. An application asks for the prompt by name, fills in the variables and sends the text in its own model request.

- **Rollback** is choosing an older version as the live one. Nothing is copied and no number is reused.
- **Any member and any API key of the organization reads.** Only an organization administrator changes, with a session or a management key.
- **Cost per version** comes from the request tag. Each version has one, `prompt:<name>@<version>`, and Analytics already groups by tag.
- **A pipeline can send the same text again.** Text equal to the latest version adds nothing.

## Invariants

1. Tokevo MUST NOT add a stored prompt to a model request. The body that the client sends is what the provider gets.
2. A saved version MUST NOT change.
3. Exactly one version of a prompt is live, and it exists.
4. A prompt MUST be read and changed only inside its organization.
5. An inference API key MUST NOT change a prompt.
6. Every change MUST be in the audit log, without the text.

## Consequences

- A prompt changes for every application within the minute that a client may keep it, without a release.
- The application needs one more call, and its own copy for when Tokevo is away.
- The cost of a version is only as complete as the tags that applications send. A tag is a label, not evidence.
- A deleted prompt is gone, with its versions. The audit log keeps that it existed.

## Alternatives considered

- **Name the prompt in the model request and let Tokevo insert it.** Rejected: it breaks the rule that bodies are forwarded unchanged, on three APIs with different shapes, and the client would no longer know what it sent.
- **Fill in the variables on the server.** Rejected: it would send customer data through one more call, for a string replacement.
- **Labels such as `staging` and `production`.** Rejected for now: a caller can already name a version number, and one live version is easier to reason about.
- **A new permission for prompts.** Rejected for now: an organization starts with two roles, and the administrator role covers it.

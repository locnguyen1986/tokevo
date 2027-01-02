# ADR-0039 — Captured calls go to Langfuse as a copy, each of them once

> **Status:** IMPLEMENTED
> **Date:** 2027-01-02
> **Supersedes / Superseded by:** —
> **Related:** [data-capture.md](../../tokevo-services/docs/reference/data-capture.md#sync-to-langfuse) · [guide](../../tokevo-docs/content/docs/getting-started/sync-to-langfuse.mdx) · [ADR-0029](0029-import-from-langfuse-as-history.md), the other direction

## Context

Research teams work in Langfuse: they score answers, build datasets and compare prompts there. The calls of an organization are already captured in Tokevo, with the person, tags, tokens and metered cost that an application would otherwise have to report itself. An export is a file at one moment, so it does not keep a project up to date.

## Decision

An organization administrator connects one Langfuse project in the data capture settings. Core then sends each captured call to it as a generation, over Langfuse's OpenTelemetry address.

- **Langfuse gets a copy.** The record stays in the organization's destination. Search, export, labels and purge keep working, and an outage of Langfuse loses nothing.
- **Everything is sent by default:** prompts, answers, tools, images, name and email, tokens and cost. The administrator can choose figures without text, codes instead of names, and only calls of certain API keys, models, people, teams or tags. Only what was captured can be sent, so the capture mode, the [capture rules](0040-capture-rules-only-record-less.md), redaction and a member's opt-out apply first.
- **A queue remembers each call.** A call that is sent twice is two rows in Langfuse, even with the same ids (seen in 4.108). So a row for each record here says whether it waits, was sent or failed. The row goes with the record when a purge or the retention deletes it.
- **The cost is Tokevo's.** A call waits a short time until its cost is metered, and Langfuse shows that figure instead of its own estimate.
- **The key is stored, encrypted** with the cipher that protects bucket secrets. The import keeps its key only in memory because it ends; a sync has to go on after a restart.
- **Members are told.** Their Captured data page says that their calls are sent, where to, and whether with text and name.

## Invariants

1. The Langfuse key MUST NOT reach a log, an answer or an audit entry, and MUST be given again when the address or the project changes.
2. A call that was not captured MUST NOT be sent, and a call imported from Langfuse MUST NOT be sent back.
3. With "figures only" a request MUST NOT carry text of a prompt, an answer or an error.
4. A problem with Langfuse MUST NOT slow down or fail a model request or its capture.
5. The address is guarded as in ADR-0029: public https unless the operator allows private ones, and no redirect.

## Consequences

- A purge in Tokevo does not delete the copy in Langfuse. The settings say so before the sync is turned on.
- A crash between the answer of Langfuse and its note in the database can send a batch again. The ids are computed from the call, so such a double can be found.
- A call that Langfuse finds too large is sent without its input, then without its output. One that it refuses does not hold up the others.
- An organization can have one project. Scores and comments made in Langfuse do not come back.

## Alternatives considered

- **Langfuse as a third destination in place of the bucket.** Rejected: Tokevo could then not search, export or purge, and an outage would lose records.
- **Let each application send its own traces to Langfuse.** This still works. It needs a change in every application, and coding agents cannot do it.
- **The old ingestion API of Langfuse.** Rejected: Langfuse replaces it with OpenTelemetry.
- **Send from the request path.** Rejected: a slow Langfuse would hold up capture.

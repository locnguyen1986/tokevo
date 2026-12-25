# ADR-0029 — Calls imported from Langfuse are history, and the key lives only in memory

> **Status:** IMPLEMENTED
> **Date:** 2026-12-25
> **Supersedes / Superseded by:** —
> **Related:** [data-capture.md](../../tokevo-services/docs/reference/data-capture.md#import-from-langfuse) · [migration guide](../../tokevo-docs/content/docs/getting-started/move-from-langfuse.mdx)

## Context

An organization that moves to Tokevo often has months of model calls in Langfuse. Without them, search and exports start empty. Reading them needs a Langfuse secret key, an address that a person types in, and minutes to hours of requests. The records also carry a cost and user names that Tokevo did not measure or check.

## Decision

An organization administrator starts an import from the data capture settings. Core reads the generations of one Langfuse project through Langfuse's observations API version 2 and puts them through the same outbox as captured requests.

- **The key stays in memory.** Only the server that runs the import holds it, and it drops it when the import ends. A restart ends the import as `interrupted`, and the administrator starts it again. Nothing is lost, because stored calls are skipped.
- **A record says where it is from.** `source` is `langfuse` on the record and on its session. The record id is computed from the organization, the Langfuse project and the observation, so a repeated import adds nothing twice.
- **The organization's rules apply.** An import needs capture to be on. It follows the capture mode, redaction, image handling and retention. A call keeps its original time, and one that is past retention is not stored.
- **What Langfuse reported stays a report.** Its cost and its user are labels inside the record.
- **The address is guarded like a capture bucket's.** It must be a public https address unless the operator allows private ones, every connection checks the resolved address, and a redirect is refused.

## Invariants

1. The Langfuse key MUST NOT reach a database, a log, an answer or an audit entry.
2. An imported call MUST NOT write token usage, a wallet, a limit or analytics.
3. A Langfuse user MUST NOT be matched to a Tokevo account.
4. A request that carries the key MUST NOT follow a redirect.
5. A purge and the retention sweep MUST remove an imported record as they remove any other.
6. An organization MUST NOT have more than one running import.

## Consequences

- A deploy in the middle of an import means that someone starts it again with the key.
- An import waits while the organization has many records to upload, so captured requests keep their place.
- One import stores at most 100,000 calls. Another import of the same range goes on from there, but reads the earlier calls again.
- Prompt blocks are aged by the day they were uploaded. After the last record that uses a block expires, the block stays for up to one more retention period. A purge removes it at once.
- Spans, scores, datasets and prompts are not imported. Self-hosted Langfuse 3 has no such API and is refused with a clear message.

## Alternatives considered

- **Keep the key encrypted in the database until the import ends.** Rejected: a crash would leave it there, and starting again is cheap because stored calls are skipped.
- **Accept a Langfuse export file.** Rejected for now: it adds a large upload and a second format, and the API already gives a date range.
- **Write token usage, so that Analytics shows the past.** Rejected: Tokevo did not serve or price these calls, and usage decides limits and bills.
- **Match users by email.** Rejected: a Langfuse user id is any text the application chose, so a match could show one person another's data.

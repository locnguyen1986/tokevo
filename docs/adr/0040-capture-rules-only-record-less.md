# ADR-0040 — Capture rules can only record less

> **Status:** IMPLEMENTED
> **Date:** 2027-01-02
> **Supersedes / Superseded by:** —
> **Related:** [data-capture.md](../../tokevo-services/docs/reference/data-capture.md#rules-sample-and-storage-limit) · [guide](../../tokevo-docs/content/docs/getting-started/data-capture.mdx) · [ADR-0039](0039-captured-calls-go-to-langfuse-as-a-copy.md)

## Context

An organization could capture every call, every tagged call, or none. One busy coding agent writes far more than a research team wants to keep, and every copy of the data, such as an export or the sync to Langfuse, carries it further. The platform's storage quota was shown but not applied.

## Decision

An administrator chooses calls by API key, model, person or agent, team and tag.

- **The choice is made once, at capture.** What is not recorded is in no bucket, no export and no Langfuse project.
- **The mode of the organization is a ceiling.** A rule says record in full, figures only, or do not record. It can lower the mode and never raise it.
- **The rule that records least applies** when several match. Rules have no order, so nobody has to think about one.
- **All other calls** have their own setting, and a percentage of their sessions can be kept. The choice comes from a hash of the session, so a conversation is kept or left out as a whole.
- **A storage limit is applied.** When it is reached, calls are recorded as figures without text. The smaller of the organization's limit and the platform's quota counts.
- **One filter** has the same fields in rules, in the Langfuse sync and in exports.
- **A preview** counts what rules would do to the calls of the last seven days before they are saved.

## Invariants

1. A rule, a sample or a full storage MUST NOT refuse, change or slow down a model request.
2. A rule MUST NOT record more than the organization's mode, an agent's ceiling or a member's choice allows.
3. The preview and the request path MUST decide the same. A test compares them on the same calls.
4. Stored rules that cannot be read mean "do not record".

## Consequences

- Rules apply to new calls. What is stored already goes with a purge or the retention.
- The storage figure is measured about once a minute, so the limit can be passed by what arrives in between. Figures are recorded after that too; they take about a kilobyte for each call.
- A deployment that holds more than its platform quota stops recording text when it is upgraded, until data is purged or the operator raises the quota.
- The preview does not know a member's opt-out or an agent's ceiling, so it can count a little too much.
- Exports are not part of the storage figure.

## Alternatives considered

- **Filter only the sync to Langfuse.** Rejected: the bucket and the exports would still grow.
- **The first matching rule applies.** Rejected: it needs an order, and a rule in the wrong place records what someone wanted left out.
- **Stop capture when the storage is full.** Rejected: figures are small, and a gap in them cannot be filled later.
- **Delete the oldest records when full.** Rejected: data would go before its retention without anyone asking for it.

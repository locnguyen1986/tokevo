# ADR-0019 — Evaluations are ordinary requests, and their scores only advise

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0013](0013-labels-are-not-evidence.md) · [ADR-0016](0016-routing-rules.md) · [models.md](../../tokevo-services/docs/reference/models.md#evaluations)

## Context

An administrator who changes a routing policy, or picks a cheaper model, needs to know what it does to answers before people meet it. The routing report shows cost and corrections, but only afterwards. A test set with known good answers shows both beforehand.

## Decision

`tokevo admin eval` reads a test set from a file, sends every case to every candidate through the public API, checks the answers, and prints each candidate's score beside its cost. A candidate is a model id, `tokevo/auto`, or `tokevo/auto` under a policy that is not saved.

- **The client runs it.** Every request, the judge's included, carries the administrator's own identity and is metered, limited and charged like any other. The server has no runner and no way around a limit.
- **The test set is a file**, kept with the code it protects, and usable as a check in CI.
- **Checks are exact text, contained text, a regular expression, a JSON schema, or a judge model.** A case passes when all of them hold. The judge is asked only when the others hold.
- **Scores can be saved.** The server keeps case names, outcomes, costs and the kind of work the classifier saw, and shows runs in the console.

## Invariants

1. An evaluation MUST NOT bypass authentication, limits, guardrails or credit.
2. A saved run MUST NOT hold a prompt, an answer or a judge's words. It names the check that failed.
3. The server MUST add up scores and costs from the case results. Totals sent by the client are ignored.
4. Saving a run MUST NOT change a policy, a price or access. Only a person changes a policy.
5. A cost that is not known MUST be shown as unpriced, never as zero.
6. A JSON schema keyword the check does not know MUST be refused, not skipped.

## Consequences

- The same command serves a person, an agent and a CI job. `--min-score` turns it into a gate.
- A run costs real money, more with a judge. The number of cases and candidates is bounded.
- A saved run is a statement by an administrator, not proof: the server cannot tell whether the client was honest.
- Runs are compared only when the test set is the same, by the digest of its content.
- A draft policy is tried through the preview endpoint, one turn at a time. Session stickiness, live canaries and escalations are not reproduced.
- A judge is a model and can be wrong or be talked round by an answer. It reads the answer as data between random markers, which lowers that risk and does not remove it.

## Alternatives considered

- **A runner on the server.** Rejected: it would need its own identity, queue, retries and spending rules, and would keep prompts in the database.
- **Test sets stored in Tokevo.** Rejected: they belong beside the prompts and code they test, with the same review.
- **Score live traffic.** Rejected: there is no known good answer, and it would read customers' content. The routing report's correction rate covers that side.
- **Switch the policy when a score improves.** Rejected: a test set covers what someone thought of. A person decides.

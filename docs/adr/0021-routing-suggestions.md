# ADR-0021 — The router suggests changes to its policy, and an administrator makes them

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0013](0013-labels-are-not-evidence.md) · [ADR-0016](0016-routing-rules.md) · [ADR-0019](0019-evals-are-ordinary-requests.md) · [models.md](../../tokevo-services/docs/reference/models.md#suggestions)

## Context

Tokevo records what every routed request cost, which answers people corrected, how each rule did, and how models did on saved test sets. An administrator had to read all of it and work out what to change. Some routers learn from such signals and change themselves.

## Decision

Tokevo reads the evidence and proposes single changes to the policy. Each proposal says what was counted, what that does not show, and holds the policy as it would be. The console opens it in the policy editor, and it takes effect when an administrator saves it there.

| Suggestion | Evidence |
|---|---|
| Another model goes first in a tier for a kind of work | It passes clearly more of the same test cases, or as many for at least 20% less |
| Try a kind of work one tier lower | The cheaper tier's model does as well on the same test cases for at least 20% less. The new rule starts in shadow |
| Start a canary of a shadow rule | At least 100 priced requests that it would have served for at least 20% less |
| Put a canary back in shadow | It fails clearly more often than its control group |
| Swap models in a tier | People correct the first model clearly more often than another |

## Invariants

1. A suggestion MUST NOT change anything. Only a person who may edit the policy saves it, with the usual checks.
2. A suggested policy MUST pass the same validation as a saved one. One that does not is left out.
3. Traffic MUST count only from the last change of the policy, so a rule is judged by what it is now.
4. "Clearly" is a test, not a feeling: an exact sign test at 1% on paired test cases, and 95% intervals that do not overlap on traffic.
5. A change that nobody has seen on live traffic MUST start in shadow or as a small canary where the policy has such a step.
6. Tags, labels and unsaved evaluations MUST NOT be read as evidence.

## Consequences

- An administrator gets a short list with numbers, or the statement that there is not enough evidence yet.
- Suggestions are computed when someone looks. Nothing is stored, and an accepted one disappears because the policy has changed.
- After a change, traffic evidence starts again from zero. Small installs see mostly suggestions from test sets.
- The correction rate compares models on different questions, and the suggestion says so.
- A suggestion that is not wanted stays in the list until the evidence or the policy changes.

## Alternatives considered

- **Change the policy automatically.** Rejected: a wrong step reaches everyone, and nobody could say why their model changed. Rules with a canary already give a safe way to go forward.
- **A learned model that predicts quality.** Rejected: it needs labelled answers and training data that a self-hosted install does not have, and it cannot explain itself.
- **Apply after a grace period without an answer.** Rejected: silence is not approval.

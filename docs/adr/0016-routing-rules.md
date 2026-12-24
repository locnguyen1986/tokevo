# ADR-0016 — Routing rules are data, and are tried before they decide

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0009](0009-forward-requests-unchanged.md) · [ADR-0013](0013-labels-are-not-evidence.md) · [ADR-0015](0015-fallback-for-any-request.md) · [models.md](../../tokevo-services/docs/reference/models.md#rules)

## Context

`tokevo/auto` chose a model from one thing: how hard a classifier thought the request was. Administrators also know facts the classifier does not: a nightly job can wait for a cheap model, one team needs the strong one, a short request without tools is easy. Changing a policy to test such an idea changed it for everyone at once.

## Decision

A routing policy holds an ordered list of rules. A rule has a condition, a target and a mode. The first live rule that matches decides; with none, the policy decides as before.

- **Condition.** Team, tag, API, tools offered, estimated input size, difficulty and kind of work. Every field that is set must hold; one of its values is enough. There is no expression language.
- **Target.** A tier of the policy, or models of its tiers.
- **Mode.** `shadow` records what the rule would choose and what the same tokens would cost there. `canary` applies it to a share of the conversations and records the rest as a control group. `on` applies it to every match.

Rules live in the policy (`model_router_policies.rules`) and in the `routing` section of `tokevo.yaml`. A preview tries them on a sample request. The routing report compares each rule's groups.

## Invariants

1. A rule MUST only choose a model. It MUST NOT change the request, its price or its limits.
2. A rule MUST only name tiers and models of its own policy, and its choice MUST pass the access policy, context window and availability checks of any other candidate. A tag therefore never reaches a model the policy does not already offer to the caller, which keeps [ADR-0013](0013-labels-are-not-evidence.md).
3. A shadow, and a canary outside its share, MUST NOT change the model that serves.
4. All requests of one conversation MUST fall on the same side of a canary.
5. A rule with an unknown field MUST be refused: a misspelt condition would otherwise match everything.
6. The classifier MUST NOT be called when a live rule matches before any rule that asks for difficulty or kind of work.
7. A request that continues a conversation the provider holds MUST keep its model, whatever the rules say.

## Consequences

- An idea can be measured on real traffic before it affects anyone.
- A matching live rule without difficulty or kind of work saves the classifier call. The report then has no difficulty and no correction for that request.
- Escalation on correction and stickiness do not apply to a request a rule decided. A size condition can move a growing conversation to another model.
- A rule can be undone by applying the previous version of the file. The policy version on each request shows which rules it met.
- The shadow cost is an estimate: another model could have answered in more or fewer tokens.
- A policy still needs a classifier, even if its rules never use one.

## Alternatives considered

- **An expression language such as CEL.** Rejected: it is hard to check, to show in a form and to explain, and the known cases need only these fields.
- **Rules that change the request**, such as its temperature or prompt. Rejected by [ADR-0009](0009-forward-requests-unchanged.md).
- **Rules that name any catalog model.** Rejected: a tag could then open a model the policy leaves out.
- **Versions and rollback inside Tokevo.** Rejected: the file belongs in version control, which already has both.

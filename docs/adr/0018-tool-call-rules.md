# ADR-0018 — Tool calls are screened in the answer, never run or rewritten

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0009](0009-forward-requests-unchanged.md) · [ADR-0013](0013-labels-are-not-evidence.md) · [guardrails.md](../../tokevo-services/docs/reference/guardrails.md#tool-calls)

## Context

Guardrails find text: secrets, personal data, words. The risk with an agent is often what it does: delete a directory, force a push, call a tool nobody meant to offer. Every such action passes through Tokevo first, as a tool call in a model's answer. The client runs it only after receiving it.

## Decision

A guardrail policy may hold `tool_call` rules. A rule names tools and, optionally, patterns their arguments must match. It allows, flags or blocks the call. Tokevo reads the call from the answer and still never runs one.

- **Rules are tried in order.** The first `allow` or `block` that matches decides. A `flag` records and goes on, so "record everything" can sit above the rules that decide. A call no rule decides is allowed.
- **A block ends the answer**, the way any output block does. The client never receives a call it could run.
- **It is part of guardrails**, not a new system: the same policies, keys, history, sandbox, matches and platform lever.

## Invariants

1. A client MUST NOT receive a tool call's arguments or its end before every rule has seen the whole call. On a Chat Completions or Responses stream it may already have seen the name.
2. Tokevo MUST NOT change, add or run a tool call because of a rule.
3. The rules MUST see the values the client receives: cloaked values are restored first.
4. An `allow` pattern MUST name its argument, and every value of that argument must match. Arguments that cannot be read never satisfy an `allow`.
5. An answer screened only for tool calls MUST NOT have its text held back.
6. Flag only, the platform lever, MUST turn a block into a flag.

## Consequences

- An organization can record what its agents ask for, then block, without changing a client.
- It is a check on what a model asks for, not a sandbox. A shell command can be written in ways no pattern foresees, and a client may run tools that never pass through Tokevo. An `allow` list with a final block on `*` is stronger than a list of bad commands.
- A tool the provider runs itself, such as an MCP server attached to the request, has already run when its call arrives. Blocking it ends the answer only.
- Realtime voice is not screened, as before.
- An answer blocked half way is charged for what the provider produced.
- There is no step where a person approves a call. That needs a request that waits, which is a separate decision.

## Alternatives considered

- **Remove the call and let the answer continue.** Rejected: the client would see an answer that asks for a tool and names none, and the model would not know why.
- **Replace the call with an explanation.** Rejected: it puts words in the model's mouth, against ADR-0009.
- **Strip forbidden tools from the request.** Rejected: it changes the body and breaks prompt caching, and it cannot look at arguments.
- **A separate firewall next to guardrails.** Rejected: administrators would keep two sets of policies, keys and matches.

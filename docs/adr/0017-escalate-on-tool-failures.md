# ADR-0017 — A stuck turn moves up a tier, within limits

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0009](0009-forward-requests-unchanged.md) · [ADR-0016](0016-routing-rules.md) · [models.md](../../tokevo-services/docs/reference/models.md#repeated-tool-failures)

## Context

`tokevo/auto` judges how hard a request sounds, before any work is done. Some easy-sounding work turns out hard. The clearest sign during a turn is an agent whose tool calls fail again and again. Leaving it on a cheap model wastes the turn; always starting on a strong model wastes the saving.

## Decision

A policy may set `escalate_on_tool_failures`. Each time that many tool steps in a row have failed within one human turn, the rest of the turn is served one tier higher.

- **The evidence is the request body.** An agent resends the conversation with every call, so core counts the failed results in it. It stores nothing, and every replica reaches the same answer.
- **A step** is the group of results between two model answers. It failed when every result in it failed. Messages marks failures itself (`is_error`). Chat Completions and Responses do not, so core reads the start and end of the output for an exit code or an error.
- **Two limits.** `max_turns` caps the turns of one conversation that may move up. `max_spend_share` caps the share of the organization's `tokevo/auto` spend of the last 24 hours that moved-up requests may take.

## Invariants

1. Once a turn has moved up, a later success in it MUST NOT move it down. It goes down only when a limit is reached.
2. The next human turn MUST start from its own tier, and MUST NOT be kept on the stronger model for its prompt cache.
3. A request held back by a limit MUST be served as if the setting were off, and MUST record which limit held it.
4. When the spend cannot be read, the turn MUST NOT move up.
5. A turn MUST NOT go above the strongest tier.
6. A request that a routing rule decided, or that continues a conversation the provider holds, MUST NOT move up.
7. The body MUST NOT be changed, and its tool results MUST NOT be stored for this.

## Consequences

- A stuck agent gets a stronger model without a person noticing first. The switch costs one uncached prompt.
- A client that shortens its history removes the evidence. A turn can then drop back, and the count of turns starts again.
- The spend share is read at most once a minute for each organization and replica, so it can be passed by a little. It is not checked until the organization has 20 auto-routed requests in the window.
- The check of plain-text output can be wrong. It takes several wrong readings in a row to matter.
- The limits are a routing choice, not a budget: a usage limit or prepaid credit still decides what may be spent.

## Alternatives considered

- **Remember failures per session in memory.** Rejected: replicas would disagree, and a restart would forget.
- **Move up after any failure.** Rejected: agents fail a call often and recover by themselves.
- **Ask the classifier whether the agent is stuck.** Rejected: it would send tool output to the classifier's provider, which today sees only what people wrote.
- **Stay on the stronger model for the rest of the conversation.** Rejected: one hard step would make every later easy turn expensive.

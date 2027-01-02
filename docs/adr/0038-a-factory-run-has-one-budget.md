# ADR-0038 — A factory run has one budget and one cost

> **Status:** IMPLEMENTED
> **Date:** 2026-12-30
> **Supersedes / Superseded by:** —
> **Related:** [token economics](../../tokevo-services/docs/reference/token-economics.md)

## Context

A software factory takes a task, and starts several coding agents to plan, write, test and review it. There are many of them, and they change quickly. They have one thing in common: they start command line agents such as Claude Code and Codex, which `tokevo launch` already connects. Each factory shows only its own cost, and stops at a budget only if its agents report what they spent.

## Decision

1. Tokevo does not become a factory and has no plugin for one. `tokevo run -- <command>` wraps any of them.
2. The wrapper puts its own `claude`, `codex` and other agents first in the command's `PATH`. Each one starts through `tokevo launch` and sends the id of one server run, which existed already (`workload_runs`). Programs that read `ANTHROPIC_BASE_URL` or `OPENAI_BASE_URL` get those too.
3. A run can have a budget. Core compares it with the run's metered cost before each request, and refuses the request with status 400 and the code `run_budget_reached`. A client does not repeat a 400, as it would a 429.
4. A budget is fixed when the run starts. It can only reduce what a run may spend: every other limit still applies.
5. The command keeps its exit code, its output and its own checks. Tokevo writes only to standard error.
6. An agent's key may start runs and report their results, only its own and without a role. Factories in CI should not need the key of a person.
7. When Tokevo served no request, the wrapper says so. That is the case when agents use a login of their own, such as a Claude or ChatGPT plan. Tokevo does not read, copy or replace such a login.

## Consequences

- One integration covers every factory that starts Claude Code, Codex, OpenCode or DeepSeek Harness by name.
- The run budget is a guard against loops and mistakes, not against the command itself: a program that has the key can send a request without the run. The wall for that is a limit on the key or its agent.
- Requests that are under way when the budget is reached still finish, so a run with many parallel agents can end a little above it.
- Copilot CLI cannot send extra headers, and Pi, Oh My Pi and Droid keep theirs in a file that outlives the run. They are not in a run, and the wrapper warns when one is installed.
- An OpenAI client that is not one of the wrapped agents has no variable for extra headers. Its requests are metered on the key and are not in the run.

## Alternatives considered

- **A plugin for each factory.** Rejected: many of them, all changing, and none would cover the next one.
- **Stop at the client.** Rejected: the client learns the cost late, and only from agents that report it.
- **A budget on a tag.** Rejected: tags never decide a price or access, except on an agent's own key, and a factory can run on a person's key.
- **A local proxy that adds the run to every request.** Rejected for now: it would carry every prompt and stream through one more process, for the few clients that the wrapper does not cover.

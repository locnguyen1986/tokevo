# ADR-0028 — A project is a name for some tags and keys, and its cost is read from usage already recorded

> **Status:** IMPLEMENTED
> **Date:** 2026-12-25
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0025](0025-metrics-per-organization.md) · [projects.md](../../tokevo-services/docs/reference/projects.md) · [tags.md](../../tokevo-services/docs/reference/tags.md)

## Context

An administrator can see cost by person, team, model, key and tag. The question that comes first is another one: what does each project cost, and what changed this week? One project is often a repository, a deployed application and a key or two, so no single one of those lists answers it.

## Decision

An organization gives a name to a set of request tags and API keys. That name is a project. Its cost is the cost of the recorded requests that carry one of the tags or used one of the keys.

- **Nothing is written on a request.** The cost is added up from the usage records when someone opens the page, for at most 92 days. A new project therefore shows its past at once, and a changed project changes its past too.
- **A tag or a key belongs to one project at most.** A request counts once in a project, however many of its sources match. A request with the tags of two projects counts in both, and once in the total of the organization.
- **What is in no project is shown,** with its cost. Tokevo suggests repositories from recorded tags and never assigns one by itself.
- **`tokevo launch` tags its requests with the repository,** as `repo:<owner>/<name>`, taken from the remote `origin`. A person can turn it off.
- **A week is compared live.** The weekly summary covers the last complete week, Monday to Monday in UTC. It splits a change into more or fewer requests, dearer or cheaper models, and the rest. An email can announce it. The email is off by default and has no figures.

## Invariants

1. A project MUST NOT grant access, choose a model, set a price or stop a request. Its monthly budget is only compared with the cost.
2. No answer about projects may name a person, rank people or show when they work. A member MUST see only the projects they used, with their own part. The whole is shown beside it only where the organization shows usage to its members.
3. The page MUST NOT read a prompt or an answer.
4. The launcher MUST send only the path of a remote. It MUST NOT send a user name, a password, a host or a local path.
5. The launcher MUST NOT add a `repo:` tag beside one that is already there, because a tag budget may require exactly one value.

## Consequences

- The costs of the projects do not have to add up to the total. The page says why.
- Two repositories with the same owner and name on two hosts have the same tag.
- A tag is what the client says. Someone who sends another project's tag adds to that project's cost.
- The page reads single requests, so a very large organization waits longer for a long period.

## Alternatives considered

- **A project id on each usage record.** Rejected: past requests would have no project, and each correction would mean rewriting records.
- **One project per request, by priority.** Rejected: the rule would decide silently which project pays for shared work.
- **Budgets that stop a project.** Rejected: a client chooses its tags, so it could leave the tag out. Usage limits already stop people, teams, keys and agents.
- **Stored weekly summaries, like the monthly reports.** Rejected: the figures of a closed week can be read again at any time.

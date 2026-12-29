# ADR-0037 — Insights opens with the week

> **Status:** IMPLEMENTED
> **Date:** 2026-12-29
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0028](0028-projects-are-names-for-tags-and-keys.md)

## Context

Three pages answered parts of one question. The weekly summary under Projects had the cost of a week, Analytics had flagged spend and the cost of results, and Insights had what people worked on. Nobody saw what a week cost next to what it was for. Insights was also hidden until a platform administrator switched it on.

## Decision

1. Insights opens with **Overview**: the last full week of the whole organization. **Delivery** (projects and results) and **Efficiency** (why the cost changed) show the same week in detail. The page from before is the last tab, **Team activity**. An address with activity filters keeps opening it.
2. Overview replaces the weekly summary. The old address and the email lead to it, and the email settings are on it.
3. Overview needs `org.admin`. Cost, results and flagged spend do not need the `insights` feature. The digest, active people and live sessions do, and the page says so where they would be.
4. Every weekly figure uses one window, Monday to Sunday in UTC, also the digest and the active people. No filter of the team activity narrows it.
5. The cost of a result is the cost linked to results of that kind. It is never the whole spend divided by a count.
6. Overview reads the endpoints that exist. It states what happened and names no cause that the data does not show.

## Consequences

- An administrator sees the week from the first day, without a switch.
- The digest in UTC is a second text next to the one in a person's own time zone. All administrators share it, so it is written once for each organization and week.
- A failed report leaves the other panels.
- Projects and work themes stay apart: a session's summary has no project.

## Alternatives considered

- **A new endpoint for the page.** Rejected: the reads exist, and each has its own permission.
- **Keep the weekly summary too.** Rejected: two pages with the same figures.
- **The reader's own time zone.** Rejected: costs are counted by UTC days, and two weeks on one page cannot be compared.

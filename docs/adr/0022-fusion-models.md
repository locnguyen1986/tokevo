# ADR-0022 — A fusion model is several ordinary requests and a judge

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** — (adds an exception to the forwarding rule of [ADR-0009](0009-forward-requests-unchanged.md) and a second kind of [ADR-0005](0005-virtual-models-fallback.md) virtual model)
> **Related:** [ADR-0005](0005-virtual-models-fallback.md) · [ADR-0015](0015-fallback-for-any-request.md) · [models.md](../../tokevo-services/docs/reference/models.md#fusion)

## Context

For some hard questions, several models that answer on their own and one that compares the answers do better than any one of them. The cost is several times that of one answer. Tokevo's records, prices, limits and credit all assume that one request has one model.

## Decision

A virtual model may have a **judge**. When it has one, its 2 to 4 candidates are not a fallback chain: each gets the request at the same time, and the judge gets the conversation with their answers and writes the reply.

Nothing about a record changes. A fusion answer is **several ordinary requests**: one for each candidate and one for the judge. Each passes the same guards, limits, credit check, guardrails, capture, price and usage record as a direct request to that model. They share a fusion id, which the response names in `X-Tokevo-Fusion-Id`, so their costs can be added up.

- **Who decides.** A platform administrator defines the model, and a caller uses it only by naming it. No request becomes a fusion by itself.
- **What the candidates get**: the request as sent, with their own model id and without streaming.
- **What the judge gets**: the request as sent, with its own model id and one user message at the end that holds the answers, numbered and without model names. It keeps the tools, the output format and the streaming of the request, so an agent or a JSON client gets an answer it can use.

## Invariants

1. Each part MUST be admitted, priced, limited and recorded as a request of its own. No part may be charged at another model's price.
2. The judge is asked when at least one candidate answered. When none did, the client gets the first failure as it is, and the judge MUST NOT be asked.
3. Tokevo MUST NOT run a tool that a candidate asks for. The judge sees the call as text, and only the judge's own call reaches the client.
4. The candidates and the judge MUST be catalog models. A fusion model cannot contain a virtual model, so one request never grows past five.
5. The judge MUST NOT start after the client has left.
6. This is the only place where Tokevo adds a message to a conversation.

## Consequences

- An answer costs the sum of its parts and takes as long as the slowest candidate and then the judge. The console says so where the model is defined, and Usage shows each part and the sum.
- One call counts as three to five requests in reports, and against request and concurrency limits.
- Credit or a limit can run out between the candidates and the judge. The candidates' answers are then charged, and the client gets the judge's refusal.
- A candidate that has not answered after four minutes is left out. It still finishes and is charged, as when a client disconnects.
- A provider that only streams cannot be a candidate. It can be the judge of a streamed request.
- A conversation that a provider stores, a background response and an answer that the request itself starts are refused with `400`.

## Alternatives considered

- **One record with several models.** Rejected: price, limits, credit, analytics and reconciliation would each need a second shape, for one feature.
- **Let any request name its candidates and judge.** Rejected: a typing error could multiply a bill, and the platform could not say which combinations it offers.
- **Return the candidate that the judge likes best.** Rejected: the judge can combine and correct, and has read everything by then.
- **Name the models to the judge.** Rejected: a judge tends to favour its own family.

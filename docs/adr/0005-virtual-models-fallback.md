# ADR-0005 — Virtual models with in-request fallback

> **Status:** IMPLEMENTED, on all three text APIs since [ADR-0015](0015-fallback-for-any-request.md)
> **Date:** 2026-12-15
> **Supersedes / Superseded by:** —
> **Related:** [models.md](../../tokevo-services/docs/reference/models.md) (direct requests, "no silent retry", `tokevo/auto`) · [remote-llm-provider.md](../../tokevo-services/docs/reference/remote-llm-provider.md) (byte-for-byte forwarding) · [byok.md](../../tokevo-services/docs/reference/byok.md) (org-key fallback) · [ADR-0002](../../ee/docs/adr/0002-attempt-admission-settlement.md) (attempt lifecycle)

Normative keywords per RFC 2119. Rules carry stable ids (`VM-n`).

---

## Context

Customers want a model name that stays put while the frontier model behind it changes, and an answer when one model is overloaded or out of capacity. Today:

- **One name, one model.** A model alias is a second spelling of one catalog model. The only virtual id is `tokevo/auto`, whose candidates are chosen by a classifier.
- **No retry against another model or provider.** A direct request reaches exactly one provider. Its 429, 529 or 5xx reaches the client as sent, "with no silent retry against a different provider" (models.md). The exceptions are credential decisions that never change the model: Claude Pool rotation (401, 403, 429) and the BYOK org-key fallback to Tokevo capacity.

The machinery for a safe retry already exists. A forward can hand an upstream rejection back before a byte reaches the client (`passthrough.Admission.AbandonOnRejection`), and BYOK uses that to run the request again as a fresh admission.

## Decision

An administrator may define **virtual models**: a platform-wide id (for example `acme/high`) that names an ordered chain of catalog models. A request naming a virtual model is served by the first candidate that accepts it, falling back down the chain within the same client request.

**VM-1 (identity).** A virtual model id MUST NOT equal a catalog model id, a model alias or `tokevo/auto`. Its candidates MUST be catalog model ids, at most 8, without duplicates, and MUST NOT name a virtual model.

**VM-2 (opt-in).** Fallback happens only for a request that names a virtual model, or that asks for it in the ways [ADR-0015](0015-fallback-for-any-request.md) adds. A request naming a catalog model or an alias keeps the single-provider rule unchanged.

**VM-3 (before the first byte).** A candidate is abandoned only while nothing has been written to the client: an upstream rejection received before core commits the response, a transport failure, or Tokevo's own capacity refusal. Once the response has started, every later failure reaches the client as it does today. Core MUST NOT replay a request after it committed a response.

**VM-4 (which failures).** A candidate is abandoned only for a status in the virtual model's `fallback_on` set. The default set is 429, 500, 502, 503, 504 and 529, plus the transport failure core reports as 502. A 400, 404, 413 or 422 never falls back by default: the same request would fail the same way elsewhere. The last candidate's answer always reaches the client as sent.

**VM-5 (credentials first).** Within one candidate, credential rotation (the Claude Pool) runs before fallback. A candidate is abandoned only after its credential source declines to rotate.

**VM-6 (one admission per attempt).** Each candidate is admitted as its own request: its own credit authorization at its own price, its own usage-limit reservation and its own capacity lease. An abandoned attempt MUST release what it held and MUST NOT be charged. It is recorded as the failed request it was (the upstream's status, no tokens, `error_class = fallback`) and settled like any upstream error, so its hold is released at once instead of waiting for the finalizer. The attempt whose answer the client receives is recorded and settled under the catalog model that served it. A candidate whose usage-limit reservation is refused (a budget that caps that model, for example a per-member limit on Opus) falls back to the next candidate the same way: nothing was forwarded, so nothing is recorded or charged. The last candidate's refusal reaches the client as the usual 429.

**VM-7 (attribution).** The response carries `X-Tokevo-Virtual-Model` (the virtual model requested), `X-Tokevo-Routed-Model` (the catalog model that answered) and `X-Tokevo-Fallback-Attempts` (how many candidates were abandoned before it). Abandoned attempts appear as failed, zero-cost requests, never as billed usage.

**VM-8 (bounded).** A request tries at most `max_attempts` candidates (default: the chain length, at most 8). Candidates that are not servable (no active offering) are skipped without an attempt.

**VM-9 (no translation).** Forwarding stays same-dialect and byte-for-byte; only the `model` value is rewritten for each candidate. A chain MAY contain a model whose provider does not speak the request's dialect; it then fails like a direct request to that model would, and its failure status decides whether the chain continues.

**VM-10 (stateful continuations).** A request that continues provider-held state (a Responses `previous_response_id`) MUST NOT fall back to another provider.

### Scope of this decision

The first delivery covered the Anthropic Messages dialect. Chat Completions and Responses use the same loop since [ADR-0015](0015-fallback-for-any-request.md).

## Invariants

- A client receives at most one response per request, from exactly one candidate.
- An abandoned attempt leaves no charge and no held authorization; its row records a failure with no tokens.
- A request that names a catalog model behaves exactly as before this ADR.

## Consequences

- **Prompt cache.** A fallback serves the turn on another model or provider, so the provider's prompt cache misses and the turn pays full input price. The conversation itself is not lost: the client resends it every turn.
- **Latency.** Each abandoned candidate adds its time to first response. Upstreams that answer 529 or 429 quickly cost little; a slow 5xx costs its full timeout.
- **Cost.** A fallback may land on a cheaper or a dearer model. The client pays the price of the model that answered.
- **Mid-stream failures are not covered.** An overload reported inside a started stream reaches the client as an error event.

## Alternatives considered

- **Extend model aliases to lists.** Rejected: aliases are a presentation rename recorded under the target id, and a list would change what every alias means.
- **Make `tokevo/auto` fall back.** Deferred here and done in [ADR-0015](0015-fallback-for-any-request.md): its candidate walk could reuse this loop later, but its tier choice is a classifier decision, and fixed chains are what customers asked for.
- **Retry inside the forwarder across providers.** Rejected: the forwarder holds one provider, one admission and one usage record. Crossing models there would mix prices and records. The handler already knows how to run a fresh admission.

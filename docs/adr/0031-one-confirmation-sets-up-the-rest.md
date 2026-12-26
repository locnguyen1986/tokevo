# ADR-0031 — One confirmation sets up the models and what depends on them

> **Status:** IMPLEMENTED
> **Date:** 2026-12-26
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0011](0011-prices-are-confirmed-and-versioned.md) · [ADR-0012](0012-one-command-setup.md) · [ADR-0005](0005-virtual-models-fallback.md) · [ADR-0021](0021-routing-suggestions.md) · [quick start](../../tokevo-docs/content/docs/getting-started/quick-start.mdx) · [models reference](../../tokevo-services/docs/reference/models.md#automatic-setup)

## Context

A new provider key used to give up to four suggested models. Everything after that was separate work in other places: the rest of the models, fallback between them, and a model that writes Insights. Many installs never got that far. A provider also lists models that the key cannot use, and that showed only when someone's request failed.

Doing all of it without asking is not acceptable either. A price decides what people are charged and when a limit stops them, and prompt summaries read what people type.

## Decision

Tokevo looks at every model a provider lists, tests the good ones, and shows one list with prices. One confirmation saves the models and sets up what depends on them. The setup page and the command line do the same through the same endpoints.

- **Recommendation.** The server marks the current chat models that have a known price, at most 24 for each provider, taking turns between the well-known makers when there are more. Every other model carries the reason it is left out.
- **Test.** Each new model gets one very short request with the provider's key, before anything is saved. A refused model is left out and named. A model that was only busy or slow is added and named.
- **Confirmation.** On the page it is the button under the visible prices. On the command line it is the command itself, which prints every price; `--dry-run` prints them first.
- **Save.** The server prices and publishes the confirmed models in one call. A model that fails is named, and the others stay.
- **Fallback.** `tokevo/best` and `tokevo/fast` are created with up to three models each. With a classifier in the catalog, a first `tokevo/auto` policy is created too.
- **Insights.** The cheapest live chat models are tried in turn until one can write. It becomes the organization's internal model, and Insights is turned on.
- **Later.** The same action runs on connected providers with their saved keys. It adds new models and shows where the list price differs from the current one.

## Invariants

1. A price from a list MUST NOT be saved before a person or their command confirms it, and a changed list price MUST NOT replace a saved one by itself.
2. A model without a known price MUST NOT be added automatically. Free is an explicit `0`.
3. The setup MUST NOT overwrite or remove what exists: prices, model groups, a routing policy, the internal model or a feature that is on.
4. Prompt summaries MUST be turned on only when that was chosen in the same action. For a shared organization the choice MUST start unticked.
5. A provider's message shown to the administrator MUST NOT contain the key.
6. Testing models, fallback and routing MUST require `admin.models.manage`, and Insights `admin.workspace.manage`, at platform scope.
7. Running it again without a change at the provider MUST change nothing.

## Consequences

- One paste and one click, or one command, lead to a working system with fallback and Insights.
- The test costs a few tokens for each new model at the provider. These requests are not in Tokevo's usage, because no person or key of an organization made them.
- What "strongest" means is a rule about model families in the code, not a measurement. An administrator changes the groups in the console, and [evals](../../tokevo-docs/content/docs/getting-started/auto-routing/evals.mdx) measure models on real tasks.
- Groups made for one provider stay as they are when a second one is added.
- Limits for each person are not set: the right amount is a decision about people.

## Alternatives considered

- **Save everything as soon as the key works.** Rejected by [ADR-0011](0011-prices-are-confirmed-and-versioned.md): nobody would have seen the prices.
- **Apply new list prices on a schedule.** Rejected for the same reason. A public list can differ from a contract.
- **Add every listed model.** Rejected: a relay lists hundreds, and people then choose from old and duplicate names.
- **Turn prompt summaries on for everyone.** Rejected: reading what staff type is the organization's decision.
- **Do it in the browser and in the command separately.** Rejected: the rules would drift apart. The server decides, and both show the result.

# tokevo-services/services/core/internal/domain/routing/accesspolicy

## policy.go

Package accesspolicy evaluates model and provider access policies.

RBAC answers "what may this person do". A policy answers "which models, and how much". They are deliberately separate: conflating them is what grew the permission catalog to 36 entries with 6 enforced. A policy is not a permission — it is an object attached to a principal, evaluated at inference time, that narrows downward.

The composition rules are OpenRouter's, adopted because they are already correct:

- model and provider allowlists compose by INTERSECTION — only what every applicable policy permits survives;
- budgets are checked INDEPENDENTLY;
- stricter always wins; a lower level may narrow, never widen.

\# Identifier contract

Model and provider identifiers are compared BYTE-EXACT (permits, below). This package does no normalization: no case folding, no trimming, no alias resolution. Callers must pass the canonical ModelPublicID and ProviderPublicID — the same strings stored in the allowlists — and the write path that stores a policy is responsible for canonicalising them on the way in, so the comparison has a single spelling to agree on.

The failure mode of getting this wrong is closed, not open: an un-normalized candidate simply does not match an allowlist entry, so permits returns false and the policy REFUSES. It cannot admit something an allowlist excludes, because the only path to true on a non-empty list is an exact hit. That makes a mismatch a visible over-block rather than a silent bypass — which is the right direction for the accident to fall, but still an outage-shaped one, so normalize at the boundary rather than relying on it.

The one genuinely open case is unrelated to spelling: an EMPTY allowlist means "all", per the empty-means-all rule. A write path that drops an allowlist while storing a policy therefore widens rather than narrows.

### `ScopeKind`

ScopeKind identifies which level a policy is attached to. Ordered from widest to narrowest — the order intersection walks.

### `EnforcementMode`

EnforcementMode mirrors usage_limit_policies' vocabulary so the staged rollout reads the same way.

### `ModeObserve`

ModeObserve evaluates and logs the decision without refusing.

### `Policy.enforces`

enforces reports whether a policy refuses rather than merely observes.

Deliberately "anything that is not observe", NOT "== block". The migration's CHECK admits exactly observe|block today, so the two readings agree now — but they diverge the moment a third mode is added, and they diverge in opposite directions. "== block" degrades an unrecognised mode to observe: a policy that names a restriction, is stored, is displayed, and quietly does not apply it. That is the failure this whole package exists to remove, and it is invisible — nothing errors, requests just stop being refused.

Failing closed makes the same mistake loud instead: a mode nobody taught this file about blocks, someone notices immediately, and the fix is one line. An unset mode on a hand-built Policy resolves the same safe way.

### `Policy`

Policy is one attachment. An empty allowlist means "no restriction at this level", matching OpenRouter's "empty means all" — NOT "nothing allowed". That distinction is the whole reason intersection is safe: a level that does not care contributes nothing rather than emptying the set.

### `Decision`

Decision is the outcome of evaluating a candidate against the composed policy set.

### `Decision.Reason`

Reason names the level that refused: the first blocking policy in widest-to-narrowest order, or — when nothing blocks — the widest policy that would have refused in observe mode. Empty when allowed.

### `Decision.Enforced`

Enforced is false when every refusing policy was in observe mode, so the caller logs the decision but lets the request through.

### `Set`

Set is the ordered collection of policies applying to one request.

### `NewSet`

NewSet orders policies widest-first so a refusal names the level a reader would expect. Order does not change the outcome — intersection is commutative — but it makes the reason stable.

### `Set.AllowsModel`

AllowsModel reports whether a model and its provider survive every applicable policy.

Evaluated per CANDIDATE, not once per request: the router may fall back to a different provider model after the first check, so callers must filter every candidate before selection and re-evaluate the actual target before every dispatch, retry, fallback and passthrough. A single admission check is trivially bypassed by any request whose fallback lands on a disallowed model.

- `var observed *Decision`: Every policy is walked, and a BLOCK refusal wins immediately.

  Returning at the first refusal regardless of mode looked equivalent and was not: with a platform policy in observe and a team policy in block that both refuse, the walk short-circuited at platform and reported Enforced=false. The team's block was never consulted, FilterModels kept the candidate, and a request a block policy forbids was logged and let through — "stricter always wins" broken by evaluation order.

  An observe refusal is remembered and only returned if nothing blocks, so observe still reports what it would have done.

### `permits`

permits applies the empty-means-all rule.

### `Set.FilterModels`

FilterModels narrows a candidate list to what the composed policy permits. This is the "filter every routing candidate BEFORE selection" half; the router must still re-check the target it actually dispatches to.

### `Candidate`

Candidate is a routing option: a model and the provider that would serve it.

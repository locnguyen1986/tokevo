# tokevo-services/services/core/internal/domain/routing/accesspolicy: tests

## policy_test.go

### `TestIntersectionNarrowsNeverWidens`

TestIntersectionNarrowsNeverWidens is the core guarantee. A lower level may only take away.

- `set := NewSet(`: Platform permits two models; the org narrows to one.
- `widening := NewSet(`: A lower level naming a model the ceiling excludes cannot re-admit it.

### `TestEmptyMeansAll`

TestEmptyMeansAll pins OpenRouter's rule. This is what makes intersection safe: a level with no opinion contributes nothing rather than emptying the set.

### `TestProvidersComposeIndependently`

TestProvidersComposeIndependently: a model may pass while its provider does not. Both dimensions intersect.

### `TestBlockBeatsObserveRegardlessOfOrder`

TestBlockBeatsObserveRegardlessOfOrder is the regression test for a review finding: returning at the FIRST refusal short-circuited a wider observe policy over a narrower block one, so a request a block policy forbids was logged and let through.

- `if got := set.FilterModels([]Candidate{{ModelPublicID: "b", ProviderPublicID: "p"}}); len(got) != 0 {`: And the candidate must actually be filtered out.
- `observeOnly := NewSet(`: The converse: observe alone still does not enforce.

### `TestRefusalNamesTheRefusingLevel`

TestRefusalNamesTheRefusingLevel keeps the observe log and the error message useful.

### `TestObserveModeDoesNotEnforce`

TestObserveModeDoesNotEnforce covers the staged rollout: the decision is computed and reportable, but the request is not refused.

### `TestFilterModelsDropsDisallowedCandidates`

TestFilterModelsDropsDisallowedCandidates is the "filter every routing candidate BEFORE selection" half.

A single admission check on the initially-chosen model is trivially bypassed by any request whose fallback lands on a disallowed one, so the router must never be offered a candidate it may not use.

- `observing := NewSet(Policy{`: In observe mode nothing is removed — the fallback list must not change shape before enforcement is switched on, or observe would alter routing.

### `TestUnknownEnforcementModeFailsClosed`

An enforcement mode this package does not recognise must BLOCK, not degrade to observe. The migration's CHECK admits only observe|block today, so this pins the direction the code fails in when that changes: a mode nobody taught accesspolicy about refuses loudly rather than silently permitting everything the policy was created to forbid.

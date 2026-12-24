# tokevo-services/services/core/internal/domain/limits/trafficlimit

## service.go

Package trafficlimit bounds live inference work independently of API key issuance and financial budgets. All replica coordination is a repository port.

### `Policy.Overrides`

Overrides use canonical scope keys, e.g. organization:42 or provider:lab.

### `Policy.Enforce`

Enforce carries the per-refusal kill switches. It is part of the policy rather than a setting of its own because it answers the same question the limits answer — what may be refused — and so it has to be visible, saved and audited in the same place.

### `Enforcement`

Enforcement turns off individual refusals that Acquire would otherwise return. All three default to ENFORCED.

The fields are named as DISABLES, and that is deliberate rather than awkward. These are safety controls, so the failure that must be impossible is the one where enforcement comes off by accident: a Policy{} literal in a new call site, a truncated request body, a field the JSON did not carry. Every one of those produces the zero value, and with this spelling the zero value is "enforce everything". An "Enabled bool" spelling would make each of those the opposite — admission control silently off, with nothing failing and nothing to notice.

Turning a check off stops the REFUSAL, never the ACCOUNTING. Leases, windows and cooldown rows are still written while a switch is off, so re-enabling one applies immediately against true current state instead of resuming from a blind spot.

### `Enforcement.DisableCooldown`

Cooldown refusals come from an upstream 429 that parked the scope. This is the switch that ends an outage the router is inflicting on itself — the stale-Retry-After case — without waiting for the cooldown to expire.

### `Enforcement.DisableConcurrency`

Concurrency and rate refusals come from our OWN limits. Both are also expressible by setting the relevant limits to zero; these switches exist so an operator can suspend enforcement in one action, and restore it in one action, without editing — and having to remember — every scope.

### `MaxConcurrent`

Upper bounds on an editable limit.

These are SANITY bounds, not policy: they exist because the limits became runtime-editable, and a mistyped extra zero in an admin form would otherwise lift admission control org-wide the moment it was saved. They are set far above any plausible real configuration — the intent is to reject an obvious slip, never to argue with an operator about capacity. A deployment that genuinely outgrows them should raise them here, in review, which is the same conversation this setting used to require for every change.

MaxOverrides bounds the per-scope override map so one edit cannot make the stored value unbounded; adminconfig applies its own length cap on top.

### `MinCooldown`

The window a single upstream refusal may park a scope for. Cooldown clamps to these, so they are the range that actually has an effect — anything the caller passes outside it is silently brought back inside.

Exported because INFERENCE_COOLDOWN_MAX is now editable from the admin console, and the form must offer the range the service HONOURS. Before this was named, the page could have offered hours against a hard 15-minute clamp two packages away and reported a saved value that changed nothing.

MinCooldown is not zero: a refusal always parks the scope for at least a moment, because a cooldown of no duration is indistinguishable from not recording the refusal at all.

### `DefaultPolicy`

DefaultPolicy is the policy an empty setting means: the conservative limits the service shipped with. Named rather than inlined because it is now three things at once — the parse baseline, the "reset to default" target the admin page offers, and the fallback when no live source is wired.

A ZERO IN ANY DIMENSION MEANS UNLIMITED, NOT BLOCKED: Acquire only enforces a dimension when its limit is above zero. That is why TPM is 0 throughout here — token-rate limiting is off by default, not set to reject everything.

### `Bucket.Enforcement`

Enforcement travels with the bucket because the refusals are decided in the repository, inside the admission transaction, where the policy is not otherwise in scope.

### `Bucket.CountsTokens`

CountsTokens reports whether this bucket's window should be counting tokens. It ignores the rate switch on purpose: the switch suppresses REFUSALS, not accounting, so a TPM limit that exists keeps its window truthful while enforcement is off and re-enabling resumes against real numbers.

### `Bucket.EnforcesTokenBound`

EnforcesTokenBound reports whether an unbounded request may be REFUSED for this bucket.

Both the admission path and the guard middleware ask this, and they must ask it the same way: the middleware refuses a non-JSON body before Acquire is ever reached, so a second copy of the rule there would keep returning a refusal the operator had switched off.

### `Service.policy`

policy is READ PER BUCKET, never captured once. The limits are an admin-editable runtime setting, and a value copy taken at construction would keep serving the boot policy for the life of the process — an operator would change the numbers, see them saved, and watch nothing happen. The provider is what makes the "hot" label true.

### `New`

New fixes the policy for the lifetime of the service. Tests and any caller that genuinely has one want this; production uses NewLive.

### `NewLive`

NewLive reads the policy from source on every admission decision, so an admin edit applies to the next request without a restart.

### `Service.Bucket`

- `return Bucket{Key: key, Limit: l, Enforcement: policy.Enforce}`: Keyed, not positional: an unkeyed literal here would silently pick up any field added to Bucket in the wrong slot.

### `Service.Acquire`

- `if b.EnforcesTokenBound() && tokens < 0 {`: ErrUnbounded exists only to serve the TPM check: a request with no token bound cannot be counted against a token limit. With rate enforcement off there is no such check, so refusing here would be a refusal the operator believes they switched off.

### `ClampCooldown`

ClampCooldown is the duration Cooldown actually stores for d: brought back inside [MinCooldown, MaxCooldown]. Exported so a caller can report the cooldown that was written rather than the one it asked for.

### `RefusalCode`

RefusalCode is the machine-readable code a capacity error is reported with: the refusal's own code (upstream_cooldown, concurrency_limit, rate_limit), traffic_token_bound_required for an unbounded request that a TPM window must refuse, and traffic_capacity_unavailable for anything else — the capacity store could not answer. It is the code trafficguard.WriteError puts on the wire, named here so the metrics that count refusals agree with the body the caller received.

### `DetachedContext`

DetachedContext preserves lease-loss cancellation while allowing usage capture to outlive client disconnect. Ordinary context.WithoutCancel would drop both.

### `Lease.KeepAlive`

KeepAlive returns a cancelable request context. Renewal is independent of a disconnected client; capacity stays reserved while terminal usage is drained. On lost coordination, cancel the upstream before the lease can expire.

## tokens.go

### `TokenReservation`

TPM is a conservative reservation budget: UTF-8 bytes plus the largest declared output bound multiplied by n. No refunds or invented usage figures. Server-side history, external tools and multimodal inputs need a separate estimator; refuse those under a token policy instead of undercounting them.

### `ReservationPlan`

ReservationPlan is everything a token reservation reads from a body except its length and its multimodal markers. Traffic-guard plans once on the captured body; the passthrough forward then prices the body it actually sends, which differs from the captured one only by the model id and stream_options edits RewriteBody makes. Neither edit touches a field the plan reads (history, tools, the output bounds, n, questions), so Plan(raw).For(body) == TokenReservationForDialect(path, body), and the body is not decoded a second time. For re-checks the two per-body inputs, the byte length and the multimodal markers, on the body it is given.

### `ReservationPlan.maximum`

Chat/Messages/Responses: the largest declared output bound and n.

### `ReservationPlan.echo`

System One: twice the questions object's bytes, and the per-question allowance.

### `ReservationPlan.images`

Images: the image count, the per-image output allowance for the requested quality, and the bytes of the body's text fields (an edit's image parts are not text and are not reserved as tokens).

### `voicePlan`

voicePlan is a transcription or a realtime session: neither spends text-model tokens a TPM window could count up front (a realtime turn is metered per turn by billing), so the request is bounded at zero tokens and counted by request alone.

### `ReservationPlan.For`

For is the reservation for body under this plan: -1 when unbounded.

- `return p.text + p.images*p.perImage`: Independent of body: the forward rewrites only the model id, and an edit's body is mostly image bytes, which are not tokens.

### `planTokenReservation`

planTokenReservation is TokenReservation's reading of raw: every check that does not depend on the body's length or its multimodal markers. For applies those two, in the same order, so For(raw) is the old TokenReservation(raw).

### `SystemOneTokenReservation`

SystemOneTokenReservation is the TPM budget for a TypeSafe System One body (POST /v1/systemone). The dialect declares no max_tokens, so TokenReservation would refuse every request under a token policy — yet its output IS bounded by the request: each answer echoes the question's own option keys (choice probabilities) and level descriptions (score legend) at most once each, plus a type tag and a handful of numbers. The state is never echoed.

The reservation is therefore the body's bytes plus twice the bytes of the questions object plus a fixed per-question allowance — derived from what the caller sent, never invented. A body without a non-empty questions object is not a System One request and stays unbounded (-1), as does one carrying any of the multimodal markers TokenReservation refuses (image_url, input_image, input_audio, document — the shared hasMultimodalMarker list): Jev is text-only and rejects them upstream, but a byte count is not an estimate of what a media block costs, so the same refusal applies here.

### `hasMultimodalMarker`

hasMultimodalMarker is the one list of body markers no byte-count estimator may reserve against, shared by every estimator so they cannot drift apart.

### `SystemOnePath`

SystemOnePath is the upstream dialect suffix of a TypeSafe System One request; the inbound route is /v1 + this.

### `ImagesGenerationsPath`

ImagesGenerationsPath and ImagesEditsPath are the Images API's upstream suffixes; the inbound routes are /v1 + these.

### `TranscriptionPath`

TranscriptionPath and RealtimePath are the voice dialects' upstream suffixes; the inbound routes are /v1 + these (and /v1/realtime/calls).

### `WebSearchPath`

WebSearchPath and WebFetchPath are the web tools' routes (/v1 + these): one call to a search provider each, with no model tokens at all.

### `IsWebToolPath`

IsWebToolPath reports a web search or web fetch route. Like a voice path it spends no text-model tokens, so TPM windows count it by request only.

### `IsVoicePath`

IsVoicePath reports a transcription or realtime route or upstream path, which TPM windows count by request only (voicePlan).

### `IsImagesPath`

IsImagesPath reports whether a route or upstream path is an Images API request, which is bounded from its image count rather than a max_tokens.

### `Estimator`

Estimator names which reservation estimator a path uses, so a plan made at one layer is only reused at another for the same estimator.

### `ImageOutputTokens`

ImageOutputTokens is the TPM allowance reserved per generated image for a requested quality. An image request declares no max_tokens, so without this every Images API request under a token policy was refused as unbounded.

The figures are the largest per-image output-token counts OpenAI publishes for the GPT Image models (1024x1536 / 1536x1024: low 408, medium 1584, high 6240); the smaller sizes cost less, so these bound every size. An absent or `auto` quality reserves the high figure. Re-check against OpenAI's pricing page when a new image model joins the catalog.

### `PlanImagesReservation`

PlanImagesReservation is the TPM budget of an Images API body: the bytes of its text fields plus n × ImageOutputTokens(quality). boundary is the Content-Type header's multipart boundary for OpenAI's edits form and "" for the JSON generations body. The plan is reusable for the rewritten body the forward sends (ReservationPlan).

### `ImageRequest`

ImageRequest is what an Images API body declares that bounds its cost: the model, the image count (1 when absent) and the requested quality, plus the bytes of its text fields for the input estimate.

### `ImageRequest.Prompt`

Prompt is the caller's prompt text, read so a multipart edit's prompt can be screened by guardrails (the form itself is not JSON).

### `ImageRequest.Multipart`

Multipart reports OpenAI's multipart/form-data edits shape, whose `model` field is rewritten in place rather than as JSON.

### `ImageRequest.Stream`

Stream reports a `stream` other than false or null: a lenient decoder reads "true" or 1 as true. The Images API is forwarded and settled as one JSON answer; a streamed one would carry no countable data[] and the per_image charge would be lost, so the handler refuses it.

### `ParseImageRequest`

ParseImageRequest reads the JSON generations body. ok is false when the body is not a single JSON object or n is not a usable count (0 \< n \<= 128). OpenAI's multipart edits form is read by ParseMultipartImageRequest with the Content-Type boundary.

THE JSON OBJECT IS WALKED KEY BY KEY, as passthrough's parseBodyShape is, and for the same reasons: `model` and `stream` are matched exactly, as the provider reads them, the fields that bound the cost by Unicode case folding because encoding/json's own struct matching is, and `n` is the MAXIMUM over every occurrence because JSON does not forbid `{"n":10,"n":1}` and this layer cannot know whether the upstream keeps the first or the last. The count is what prices and reserves the request, so the only bound that holds for both readings is the larger one.

### `imageCount`

imageCount reads one `n` value. Absent or null is "not declared" (0, true); a quoted value, a non-integer or a count outside 1–128 is unreadable, which the caller refuses rather than guesses at.

### `MaxMultipartTextBytes`

MaxMultipartTextBytes bounds one text field of the edits form. A prompt is a sentence or a paragraph; anything near this is not one, and a field read only up to a cutoff would be screened and bounded only up to that cutoff.

### `ParseMultipartImageRequest`

ParseMultipartImageRequest reads OpenAI's multipart/form-data edits body with the boundary the Content-Type header declared — the one the upstream will parse with. The body's own first line is never consulted: a form whose preamble carries a different delimiter would otherwise be read here under one boundary and upstream under another. File parts (the images and the mask) count no text. ok is false for a form with no parts, an n outside 1–128, a text part longer than MaxMultipartTextBytes, or more than one `model`, `prompt` or `quality` part: the rewrite and the guardrail screen act on ONE value, and an upstream that reads the other part (Go's FormValue takes the first, others the last) would be served a model that was never priced, a prompt that was never screened or a quality that was never reserved for. `n` is the maximum over its parts, as for JSON.

- `return ImageRequest{}, false`: A text field this layer could not read in full is one it cannot screen or bound in full.
- `if parts == 0 || seen["model"] > 1 || seen["prompt"] > 1 || seen["quality"] > 1 {`: No parts is not a form; a second model, prompt or quality part is a form whose single rewritten, screened or reserved value an upstream might not be the one to read.

### `TokenReservationForDialect`

TokenReservationForDialect picks the estimator for a route or upstream path. It is the ONE dispatch point: the traffic guard (inbound /v1/systemone) and the passthrough capacity reservation (upstream /systemone) both go through it, so a dialect that needs its own estimator cannot be bounded at one layer and refused at the other.

### `IsSystemOnePath`

IsSystemOnePath reports which estimator a route or upstream path uses.

### `PlanReservation`

PlanReservation is TokenReservationForDialect's parse of raw, reusable for a rewritten copy of it (ReservationPlan).

- `return PlanImagesReservation(raw, "")`: Header-less callers see the JSON shape only; the multipart edits form needs its Content-Type boundary (PlanImagesReservation).

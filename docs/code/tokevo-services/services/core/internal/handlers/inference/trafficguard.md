# tokevo-services/services/core/internal/handlers/inference/trafficguard

## guard.go

### `unknownModelKey`

unknownModelKey marks a request the model gate (handlers/inference/modelgate) proved names a model nothing can serve: not the platform catalog, not the organization's own keys. Such a request is answered 404 by its dialect handler, so traffic-guard lets it through without the capacity transaction.

### `ErrUnknownModelForward`

ErrUnknownModelForward is the refusal passthrough.Forward writes if a request exempted as an unknown model ever reaches an upstream forward. It cannot happen while the gate and the handlers agree (they read one per-request resolution memo); the check exists so that a future drift fails closed, as a 503, instead of serving a request that skipped the guard.

### `ExemptUnknownModel`

ExemptUnknownModel is the model gate's mark (see unknownModelKey). Only the gate may call it, and only after proving the model unservable.

### `ExemptedAsUnknownModel`

ExemptedAsUnknownModel reports the mark. passthrough.Forward refuses such a request (ErrUnknownModelForward).

### `IsGeneration`

Protect generations, not model-list, identity, login or polling reads. A realtime session is opened with a GET (the WebSocket upgrade), so it is the one generation that is not a POST.

### `Middleware`

- `if ExemptedAsUnknownModel(c) {`: A request for a model nothing can serve pays no capacity transaction: its handler answers 404 before any upstream work. The consequence, stated because it is deliberate: such requests are not counted in RPM windows and write no lease rows.
- `tokens := int64(-1)`: Two separate questions, and conflating them is what let the rate kill switch leak a refusal it was supposed to retire:

  ```text
  counts    — is any TPM window counting? Independent of the switch,
              because a switch suppresses refusals, never accounting.
  mustBound — may an unbounded request be REFUSED? This is the one
              the switch turns off.
  ```
- `tokens = planReservation(c, c.FullPath(), nil).For(nil)`: Voice requests carry audio, not a max_tokens, and a web search or fetch spends no model tokens: bounded at zero tokens and counted by request (trafficlimit voicePlan). The body is not read; a WebSocket upgrade has none.
- `contentType := c.ContentType()`: An Images API edit is OpenAI's multipart form, bounded from its own fields (trafficlimit.PlanImagesReservation); every other generation is JSON or unbounded.
- `} else {`: Falls through unbounded; see the note below on what that costs.
- `tokens = planReservation(c, c.FullPath(), raw).For(raw)`: Per-dialect: a System One body has no max_tokens and is bounded from its questions instead; a multipart image edit is read with its Content-Type boundary. The passthrough capacity reservation uses the same dispatch, so the two layers agree.
- `acquireStart := time.Now()`: THE EXCEPTION to "a switch suppresses the refusal, never the accounting", stated here because it is the one place the invariant does not hold.

  A request TokenReservation cannot bound — a non-JSON body, a multimodal or server-side-history payload, or simply one that declared no max_tokens — reaches Acquire as -1 and is counted as zero. With the rate switch ON such a request is refused instead, so the gap only exists while enforcement is off: for its duration the minute's token window UNDERCOUNTS, and re-enabling the switch resumes against that undercount for the remainder of the current minute.

  Nothing better is available. Every number that could be put here would be invented, and an invented token figure is worse than a known and bounded gap — TPM limits are the one dimension where guessing high throttles real traffic and guessing low is the same undercount with extra steps. The request count is exact regardless.

### `guardBody`

guardBody returns the request body for the token reservation. The model gate runs first and has usually captured it already (middlewares.CaptureRawBody); reading that copy saves a second 32 MiB-bounded buffer. A body the capture found too large reads as too large here too. Otherwise the body is read and put back, as before the gate existed.

### `reservationKey`

reservationKey memoizes the token-reservation parse of the captured body: traffic-guard makes it, the passthrough forward reuses it through ReservationFor.

### `ReservationFor`

ReservationFor is trafficlimit.TokenReservationForDialect(path, body) for the body a forward sends, where raw is the request's captured body and body is raw or its rewrite. When traffic-guard already planned this very raw buffer under the same estimator, the plan is reused and body is not parsed again; otherwise it is computed from body as before.

### `multipartBoundary`

multipartBoundary is the Content-Type boundary of an Images API edit, "" for every other request. The body's own delimiter line is never used: the upstream parses the form with the header's boundary, so this layer must too.

### `CapacityOutcome`

CapacityOutcome classifies a capacity acquire for the admission stage series: a limit or bound refusal is the customer's answer (rejected); any other failure, such as the store being unreachable, is an error.

### `rejectAtGuard`

rejectAtGuard counts a traffic-guard refusal and writes it.

### `WriteError`

WriteError renders a capacity error. It does not count it: the same body is written for traffic-guard's scopes and for the provider capacity step, and each caller records its own stage (inferencemetrics).

- `dialect := refusaldialect.Of(c)`: The flat envelope repeats the code as its message and stays byte-for-byte what it was. A route that answers in its own dialect (refusaldialect) gets a sentence instead, because that message is what Claude Code and omp print; retryable and retry_after_seconds stay top-level siblings.

### `Message`

Message is the sentence a dialect-shaped traffic refusal carries. It names the kind of limit and the wait, never the policy's numbers or other callers.

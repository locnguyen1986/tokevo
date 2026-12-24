# tokevo-services/services/core/internal/handlers/inference/modelgate: tests

## bare_id_families_test.go

### `TestBareIDFamiliesMatchTheDialectNormalizations`

The bare-id step pins the same families to the same vendors as the Messages and System One normalizations, so it can never send a bare id to a vendor the dialect would not choose. Adding a dialect normalization without its family (or the reverse) fails here.

## modelgate_test.go

### `run`

- `domainmodel.MemoizeResolution(c.Request.Context(), "__probe__", false, domainmodel.Resolution{})`: A memo exists when the gate resolved: a write to it reads back.

### `TestUnknownModelIsExemptedAndKnownIsNot`

- `` if got.rawBody != `{"model":" acme/known ","max_tokens":5}` { ``: The body is captured once and replayed unchanged.

### `TestDialectLookupsMatchTheHandlers`

- `for _, id := range []string{"claude-nope", "anthropic/claude-nope"} {`: Messages retries a bare Claude id as anthropic/…, but a Claude id is also one the handler may discover: never exempted.
- `if got.memo || len(res.calls) != 0 {`: No memo either: the handler's post-refresh lookup must see the rows the refresh wrote, not a miss remembered from the gate.

### `TestUndecidableRequestsAreLeftToTrafficGuard`

- `` if got := run(t, New(res, keys, DefaultDialects()...), "/v1/systemone", `{"model":"ghost"}`, true, contract... ``: System One has no org keys, so an org with keys does not matter there.
- `` if got := run(t, New(res, keys, DefaultDialects()...), "/v1/images/generations", `{"model":"ghost","prompt"... ``: Nor do images: an unknown image model is answered 404 without a capacity transaction.
- `` if got := run(t, New(res, nil, DefaultDialects()...), "/v1/chat/completions", `{"model":"ghost"}`, false, c... ``: Nor does a platform without BYOK wired.

## peek_test.go

### `TestPeekModelAgreesWithTheDecoderOrRefuses`

- `` {`{"Model":"folded"}`, "", false}, ``: another key to the provider
- `` {`{"model":"a","model":"b"}`, "b", true}, ``: the last one wins, as in the decoder walk
- `` {`{"model":"a","x":{"model":"nested"},"y":[1,2,{"z":null}]}`, "a", true}, ``: nested keys are not top-level
- `` {`{"model":"m","s":"back\\\\slash"}`, "m", true}, ``: an escaped backslash elsewhere is fine
- `` {`{"mod\u0065l":"escaped-key"}`, "", false}, ``: Refused: the decoder could read these differently, or they carry no model.

### `FuzzPeekModel`

FuzzPeekModel: whenever peekModel answers for a valid JSON body, it answers exactly what the decoder walk reads.

## replay_test.go

### `replayStack`

replayStack mounts the gate in front of a stand-in dialect handler that answers an unknown model the way the real ones do (404, JSON, the model in the message) and counts how often it ran. X-Test-Org picks the request's organization; X-Test-Anonymous drops the principal.

### `replayStack.extraHdr`

- `extraHdr bool`: the handler sets a header of its own

### `replayStack.plain404`

- `plain404 bool`: the handler answers 404 without noting an unknown model

### `TestReplayAnswersARepeatByteForByteWithoutTheHandler`

- `if d := inferencemetrics.RejectCount(inferencemetrics.StageModel, inferencemetrics.CodeModelNotFound) - rej...`: Every unknown-model 404 stays on the existing reject series.
- `` if got := s.post("/v1/chat/completions", `{"model":"  ghost/model ","stream":true}`, 9, false); got.Body.St... ``: Same model, padded and in another field order: the same record.

### `TestReplayAnswersAMalformedBodyNamingARecordedModelWith404`

The documented difference: once a model is recorded for an organization, a body malformed inside another member is answered with that 404 rather than the handler's 400. Both are refusals and nothing is forwarded.

- `` if got := s.post("/v1/chat/completions", `{"model":"ghost/model"`, 9, false); got.Code != http.StatusBadReq... ``: A body whose top level cannot be read is never replayed.

## virtual_test.go

### `TestVirtualModelIsNeverExempted`

A virtual model id is no catalog model, yet its handler serves it through its candidates (ADR-0005). Marked unknown, the forward would refuse it (trafficguard.ErrUnknownModelForward), which is what happened on the relay.

- `` if got := run(t, g, path, `{"model":"acme/ghost","messages":[]}`, true, contract.PrincipalAPIKey); !got.exe... ``: An id that is neither a model nor a virtual model is still exempted.

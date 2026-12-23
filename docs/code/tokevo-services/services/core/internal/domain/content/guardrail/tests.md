# tokevo-services/services/core/internal/domain/content/guardrail: tests

## guardrail_test.go

### `fakeAWS`

Fake credentials shaped like the real ones (not documentation examples, which the vendored ruleset allowlists on purpose).

### `TestPasswordInURLAndPrivateKey`

- `armor := "RSA " + "PRIVATE KEY-----"`: The armor is assembled so the repository's own secret scan does not read this synthetic fixture as a key.

### `TestPIIValidators`

- `"order 9123 4567",`: a local SG number needs a context word

### `TestNationalIDs`

- `"ref 912-40-1234",`: ITIN group 40 is never issued
- `"lot 912701234",`: a bare ITIN needs a context word
- `"id 011000015",`: a routing number needs a context word
- `"code QQ123456C and AB123456E",`: Q prefix and E suffix are not allocated
- `"build ab123456c",`: NINO has no check letter, so only upper case counts
- `"order 943 476 5919",`: NHS needs a context word
- `"id 185057800608491",`: unspaced NIR needs a context word
- `"FIN M1234567N",`: the F/G table, not the M one

### `TestCloakRoundTrip`

- `again := rt.Input([]byte(body), "/chat/completions", EventMeta{})`: the same value (case-folded) gets the same stand-in
- `` answer := `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"Wrote to ` + standInIBAN + ``: non-streaming answer is restored, including tool-call arguments
- `other := &Runtime{OrgID: 8, Policy: rt.Policy, Settings: DefaultSettings(), Cloaker: NewCloaker([]byte("tes...`: a different org key yields different stand-ins

### `TestStreamBlockInSummaryOnlyText`

Text that only appears in a summary event (here response.output_item.done with no deltas before it) still ends the stream on a block rule, instead of going out restored and unmasked.

### `TestTokevoKeyRuleFollowsPrefix`

The Tokevo key rule follows the configured key prefix.

### `TestStreamUnterminatedTailIsScreened`

An upstream that ends without the final blank line still has its last event screened, not relayed raw.

### `TestPIIBesideOtherNumbers`

- `"rows 4000 1200 1111 0000 3112 9500 2210",`: no card in the row
- `"contact 1200 9123 4567 8000",`: four-digit groups, not a phone
- `"4 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 22 33",`: Luhn passes, not written like a card

### `TestOnlyDataURLsAreSkipped`

Text that begins with "data:" is not a data URL.

### `TestInputReadsWhatTheForwardAccepts`

The forward accepts any body encoding/json does, so the screen has to read it or say that it cannot.

## service_test.go

### `flakyRepo`

flakyRepo fails policy reads while down is set, and can hold a read until released.

### `TestFailClosedSurvivesInvalidationAndAFailedReload`

A write invalidates the cache, and a reload that then fails must neither turn a fail-closed organization open nor drop its last known policy.

### `TestSharedLoadIgnoresTheFirstCallersCancellation`

The shared load is detached from the request that started it: that caller going away does not fail the others waiting on the same load.

### `countingRepo`

countingRepo counts platform and policy reads.

### `TestNoReadPerRequestWithoutPlatformRowOrDuringAnOutage`

With no platform row (the state until an admin saves one), the default is cached, and a failing policy reload is retried after a backoff: neither costs a database read per request.

### `TestColdLoadFailureIsBackedOff`

A first load that fails (no entry to fall back on) is not retried on every request either.

## stream_equivalence_test.go

### `streamFormat`

streamFormat renders one text as an answer and as a stream, and reads the text a client would see back from both.

### `eventsOf`

eventsOf decodes the data of every event of a stream.

### `streamFormat.whole`

whole is the text of the same answer without streaming.

### `pieces`

pieces cuts s into pieces of n bytes, never inside a character (a delta is a JSON string, so it cannot carry half of one).

### `equivalenceCase.name`

- `name, value, text string`: value must be gone from text's answer

### `TestStreamMatchesWholeAnswerAtEveryBoundary`

A streamed answer reads the same as the same answer without streaming, wherever the provider cuts it: at every position, and into pieces of every small size down to single bytes. Text before and after the value makes sure that the stream has to release text on both sides of it. With -short (and the race detector, in CI) only some of the cuts are tried.

- `rt := runtimeFor(t, tc.policy)`: Cases share rules and normalizing writes to them, so it comes first.

### `TestStreamMatchesWholeAnswerOnRandomMixes`

The same holds for values, fragments and ordinary text mixed at random, under many rules at once. The seeds are fixed, so a failure repeats.

## stream_test.go

### `TestStreamBlocksWhatTheWholeAnswerBlocks`

An output block sees the same matches as a mask, also when what identifies the value left the holdback long ago.

### `TestStreamHoldIsBounded`

A stream never holds more than the limits say, whatever the pattern, and a match that never ends is masked instead of let through.

- `got, _, _ = strings.Cut(got, "\n<<")`: the done event masks one time too

### `TestRestorePrefersTheLongestStandIn`

A stand-in split across chunks is restored, and one that begins another stand-in does not win over it.

### `TestStreamScreensEveryField`

Every field that a non-streaming answer is screened in is screened in a stream too.

### `TestStreamKeepsReasoningBeforeTheAnswer`

Reasoning that is still held goes out before the answer that follows it.

### `TestStreamRestoresCustomToolInput`

A custom tool call gets the real value back, in the deltas, the done event and the finished item.

### `TestStreamToolArgumentsMatchTheWholeAnswer`

Tool arguments are masked where their name identifies the value, as in a non-streaming answer, and stay valid JSON.

### `TestStreamRecordsAMatchOnce`

Responses repeats a text in up to four summary events; its match is one.

### `TestUnscreenableAnswerFollowsFailMode`

The same holds for the answer, whole or streamed.

## voice_test.go

### `TestRuntimeAllowsUnscreenedVoice`

- `reverted, err := svc.Revert(ctx, 9, p.PublicID, 1, "admin")`: A revert restores the version's own setting.

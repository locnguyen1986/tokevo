# tokevo-services/services/core/internal/domain/limits/trafficlimit: tests

## live_policy_test.go

The limits became an admin-editable runtime setting. These cover the two properties that makes true: the service must READ the policy per decision rather than capture it, and the parser must refuse a value no operator could have meant.

### `TestNewLiveReadsThePolicyPerBucket`

- `current.Organization = Limit{Concurrent: 320, RPM: 6000}`: The edit an administrator makes on the settings page: no reconstruction, no restart. A value copy taken in the constructor would keep answering 32.

### `TestNewLiveWithoutSourceServesDefaults`

- `svc := NewLive(nil, nil, func() string { return "id" })`: An unwired source must not panic on the admission path; the defaults are the safe answer because they are the tightest.

### `TestNewKeepsAFixedPolicy`

- `p := DefaultPolicy()`: The static constructor still exists for callers that genuinely have one policy; it must not observe later mutation of the value passed in.

### `TestParsePolicyRejectsValuesAboveTheCeiling`

- `for _, tc := range []struct {`: The ceiling exists because the setting is now editable online: a mistyped extra zero would otherwise lift admission control the moment it saved.

### `TestParsePolicyEmptyMeansDefaults`

- `got, err := ParsePolicy("")`: The setting being unset is not "no limits": it is the shipped policy.

### `TestParsePolicyRoundTripsTheProductionShape`

- `` raw := `{"organization":{"concurrent":320,"rpm":6000,"tpm":0},"user":{"concurrent":80,"rpm":1200,"tpm":0},` + ``: The value deployed today, so a save from the admin page cannot produce something the parser then refuses.

## reservation_plan_test.go

The reservation plan against the estimators it was factored out of. TokenReservation and SystemOneTokenReservation must give exactly the old figures, and a plan made on one body must price a rewrite of it (a different model id, an added stream_options) exactly as a fresh estimate of the rewrite would.

the pre-change estimators, verbatim but for their names

### `rewrite`

rewrite stands in for passthrough.RewriteBody's two edits (that package imports this one): the model id replaced and stream_options set, both at the top level. The equivalence only needs "a top-level edit to model and stream_options", which is what RewriteBody makes.

## service_test.go

### `TestEnforcementDefaultsToEverythingEnforced`

- `var zero Policy`: The zero value has to be the SAFE value. A Policy literal in a new call site, a body that omitted the block, a fixture that never mentioned it — all of them land here, and every one of them must still refuse.
- `parsed, err := ParsePolicy("")`: An empty setting is the most common case of all.

### `TestParsePolicyCarriesTheSwitchesAndLeavesTheRestEnforced`

- `` parsed, err := ParsePolicy(`{"enforce":{"disable_cooldown":true}}`) ``: Naming one switch must not disturb the other two: a partial object is decoded OVER the defaults, so the untouched fields keep enforcing.
- `if parsed.Organization != DefaultPolicy().Organization {`: And the limits are untouched by a policy that only names a switch.

### `TestPolicySwitchesSurviveTheStorageRoundTrip`

- `want := DefaultPolicy()`: The page stores the policy as JSON and the admission path parses it back. A switch lost in that round trip would read as "saved" and enforce anyway.

### `TestBucketCarriesTheSwitchesToTheRepository`

- `policy := DefaultPolicy()`: Refusals are decided inside the admission transaction, where the policy is not in scope. If Bucket does not carry them, the switches are settings that nothing reads.
- `policy.Overrides = map[string]Limit{"organization:1": {Concurrent: 9}}`: An override replaces the LIMIT, never the switches: they are policy-wide.

### `TestDisablingRateAlsoRetiresTheUnboundedRefusal`

- `policy := DefaultPolicy()`: ErrUnbounded exists only to serve the TPM check. With rate enforcement off there is no such check, so refusing an unbounded request would be a refusal the operator believes they switched off.

### `countingRepo`

countingRepo admits everything; it exists so Acquire can reach past the pre-flight checks without a database.

### `TestTheTokenBoundPredicatesSplitCountingFromRefusing`

- `withTPM := Bucket{Key: "organization:1", Limit: Limit{TPM: 1000}}`: The guard middleware refuses a non-JSON body BEFORE Acquire is reached, so it has to ask the same questions Acquire asks. These two predicates are the shared answers; a second copy of either rule is how the rate switch leaked a refusal it was supposed to retire.
- `switched := withTPM`: Switch off: still counting, no longer refusing.
- `none := Bucket{Key: "organization:1"}`: No TPM limit at all: neither.

## tokens_images_test.go

### `TestPlanImagesReservation_BoundsFromTheImageCount`

An Images API body declares no max_tokens, so the token-bound estimator refuses it; the images estimator bounds it from the image count and the requested quality instead, at both layers (the inbound route and the upstream suffix).

- `` one := []byte(`{"model":"m","prompt":"p"}`) ``: Absent n and quality: one image at the high figure.
- `plan := PlanReservation("/v1/images/generations", body)`: The plan does not depend on the body it is applied to: the forward rewrites only the model id.

### `TestParseImageRequest_ReadsTheMultipartEditsForm`

- `withPreamble := append([]byte("--decoy\r\nContent-Disposition: form-data; name=\"n\"\r\n\r\n99\r\n"), raw...)`: The boundary is the header's, never the body's: a preamble carrying a different delimiter changes nothing, and the wrong boundary reads no form.

### `TestParseImageRequest_TakesTheLargestCountAndRefusesAmbiguousForms`

`n` is what prices and reserves an image request, so the parser keeps the MAXIMUM over duplicate and case-variant keys (an upstream may read either), reads `stream`, and refuses a multipart form with two model parts (the rewrite could leave an upstream on a model that was never priced).

- `for _, dup := range []string{"prompt", "quality"} {`: The same for prompt (the screen sees one value) and quality (the reservation uses one value); an upstream may read the other part.
- `buf.Reset()`: A text part past the read limit is screened and bounded only up to the cutoff, so it is refused rather than partly read.

## tokens_test.go

### `TestSystemOneTokenReservation_BoundsFromTheQuestions`

- `if TokenReservation([]byte(body)) != -1 {`: The generic estimator refuses the same body: no max_tokens.

### `TestTokenReservationForDialect_RoutesSystemOneAtBothLayers`

- `for _, path := range []string{"/v1/systemone", "/systemone", "/systemone/"} {`: The inbound route (traffic guard) and the upstream suffix (passthrough capacity reservation) must agree, or the request is bounded at one layer and refused as unbounded at the other.

# tokevo-services/services/core/internal/handlers/platform/adminconfig: tests

## audio_test.go

### `TestAudioFieldsCoverEveryAudioKey`

The form covers every audio setting, once, in the console's order.

### `TestAudioSettingsAreHot`

Every audio setting applies without a restart; the page says so only because the registry does.

### `TestAudioValuesAreValidatedByTheRegistry`

A save is validated by the same validators the generic editor runs, before anything is stored.

## cooldown_default_test.go

### `TestTheAdminCooldownDefaultIsSixtySeconds`

The admin default: "Restore defaults" on the traffic-limits page puts the cooldown ceiling back to 60 s, and the operator's upper bound stays at the 15-minute clamp the store enforces, so the page still offers the whole range the router honours.

- `if got, err := parseCooldownSeconds(""); err != nil || got != 60 {`: An unset stored value reads as the shipped default.

## signin_methods_test.go

### `fullView`

A deployment that can serve everything, with Google on and the email methods at their env defaults.

### `TestPlanWritesOnlyWhatChanges`

- `Password:  boolp(true),`: already on: not rewritten

### `TestPlanNeverLeavesNobodyAbleToSignIn`

- `if _, refusal := planSignInChange(v, signInChange{Google: boolp(false), Password: boolp(false)}); refusal =...`: Google and password are the only two methods on.
- `if _, refusal := planSignInChange(v, signInChange{Google: boolp(false), Password: boolp(false), EmailCode: ...`: Swapping one for another in the same save is allowed.
- `only := fullView()`: Self sign-up is not a way in by itself.

### `TestPlanNeedsTheAuthServiceOnlyForEmailMethods`

- `if _, refusal := planSignInChange(down, signInChange{Google: boolp(false)}); refusal == nil || refusal.Code...`: With auth unreachable its methods count as off, so removing the last button is refused rather than assumed safe.

### `fakeConfigStore`

fakeConfigStore stands in for the settings service. Like the real one it publishes a new runtime snapshot after every write, which is where the handler reads the buttons in force from; the stored row is only consulted for whether an override exists.

### `fakeSignIn.err`

- `err    error`: returned by Get: the service is unreachable

### `fakeSignIn.putErr`

- `putErr error`: returned by Put and Reset: the service refused the write

### `fakeSignIn.resetKeys`

resetKeys records the keys of each per-key Reset; a full reset records nil.

### `fakeSignIn.failPutAfter`

failPutAfter makes Put fail once this many have succeeded (0 = never), to exercise a rollback that cannot complete.

### `signInHandler`

- `cfgStore.publish(cfgStore.boot.LoginMethods)`: Publish the boot snapshot, as core does at start, and leave none behind.

### `TestSignInMethodsEndToEndThroughTheHandler`

- `` status, body = call(r, http.MethodPut, "/sign-in-methods", `{"microsoft":true,"email_code":true}`) ``: One save changes both halves.
- `before := len(cfgStore.updates)`: Refusals are 4xx with a stable code and write nothing.
- `status, body = call(r, http.MethodDelete, "/sign-in-methods/override", "")`: Reset clears both halves.

### `TestAuthRefusalsAreRelayedWithTheirCode`

- `auth.putErr = &signinsettings.Error{Status: http.StatusConflict, Code: "not_configured", Message: "not conf...`: The auth service refuses even though the console thought it possible (for example its configuration changed under us). Nothing is half-saved.

### `TestAFailedSaveRollsTheAuthHalfBack`

A failed save must not leave the auth half applied.

- `auth.state.Overrides = map[string]bool{"password": true}`: password already has an override (on); email_code has none.

### `TestARollbackThatFailsIsReportedHonestly`

- `auth.state.Overrides = map[string]bool{"password": true}`: so restoring means a Put
- `auth.failPutAfter = 1`: the write lands, the restore does not

## traffic_policy_test.go

### `TestToPolicyRequiresEveryField`

- `for _, tc := range []struct {`: Zero means UNLIMITED, so an omitted field must not be read as zero: that would let a truncated request remove a limit and return 200.

### `TestToPolicyKeepsAnExplicitZero`

- `dto := completeDTO()`: Unlimited must still be expressible — the requirement is that it be DELIBERATE, not that it be impossible.

### `TestToPolicyMapsEveryScope`

- `dto := policyDTO{`: A copy-paste slip in the scope table would silently leave one scope at its zero value, i.e. unlimited, with nothing else failing.

### `TestPolicySurvivesTheStorageRoundTrip`

- `dto := completeDTO()`: The write path is: DTO -> Policy -> JSON -> override store -> ParsePolicy on the admission path. Anything the page can submit must come back out of that unchanged, or the numbers shown after saving are not the numbers in force.

### `TestOutOfBoundsPolicyIsRefusedBeforeStorage`

- `dto := completeDTO()`: The handler validates by round-tripping through the same parser the admission path uses, so the ceiling applies to the typed endpoint too.

### `TestBoundsReportTheDomainNumbers`

- `b := bounds()`: The form disables submission using these; hard-coding them in the response would let the two drift and show a bound the server ignores.

### `TestIsHotReadsTheRegistry`

- `entry, ok := adminconfig.RegistryMap[trafficPolicyKey]`: Regression: this was read from the entry returned by GetEntry, where Reload is a COMPUTED field only the list path decorates. It came back as the zero value, so the page told every operator their save needed a core restart when it applies on the next request.

### `TestRegistryValidatorRejectsAnInvalidPolicy`

- `validate := adminconfig.RegistryMap[trafficPolicyKey].Validate`: The generic /config path writes this key through the overlay validator. Both paths must refuse the same values, or the typed page is only as safe as whichever endpoint the operator happened to use.

### `TestCooldownMaxIsEditableAndHot`

- `entry, ok := adminconfig.RegistryMap[cooldownMaxKey]`: The whole point of moving this onto the page is that a stale cooldown can be shortened WHILE it is holding traffic down. If the key ever slips back to editable-restart, the page would still save it and the operator would still be parked until the next deploy.

### `TestCooldownDefaultMatchesTheCatalog`

- `raw := adminconfig.RegistryMap[cooldownMaxKey].DefaultValue`: "Restore defaults" must put back what the deployment actually ships. The catalog is the source of truth for the default; a hand-written 900 here would keep reporting 15m after someone changed the envDefault.

### `TestParseCooldownSeconds`

- `{"", defaultCooldownMaxSeconds, false},`: unset means the shipped default
- `{"900", 0, true},`: a bare number is not a duration

### `TestValidateCooldownSecondsMatchesWhatTheRouterHonours`

- `if err := validateCooldownSeconds(-1); err == nil {`: The endpoint may only accept values trafficlimit.Cooldown will actually apply. It clamps to [MinCooldown, MaxCooldown], so anything outside that would be stored, echoed back to the operator, and then ignored.

### `TestCooldownSurvivesTheStorageRoundTrip`

- `for _, seconds := range []int64{minCooldownSeconds, 1, 90, 900, maxCooldownSeconds} {`: The form edits seconds; the store holds the duration string config parses off the environment. A value that does not come back out as itself would show one number after saving and enforce another.
- `if err := adminconfig.RegistryMap[cooldownMaxKey].Validate(stored); err != nil {`: And the generic /config editor must accept what the typed page writes.

### `TestRegistryValidatorRejectsAnInvalidCooldown`

- `validate := adminconfig.RegistryMap[cooldownMaxKey].Validate`: Both write paths must refuse the same values, or the typed page is only as safe as whichever endpoint the operator happened to use.
- `for _, bad := range []string{"", "900", "-5m", "0s", "16m", "24h", "forever"} {`: "16m" is the interesting one: it is a perfectly good duration that the router would silently clamp back to 15m, so storing it would mean the configured value and the enforced value disagree.

### `TestCooldownIsOptionalOnTheWire`

- `var absent policyDTO`: Unlike a limit, an omitted cooldown is NOT an error: it means "leave the stored one alone", which keeps a client that predates this field working and makes a truncated request safe rather than destructive.
- `var zero policyDTO`: An out-of-range value must reach the handler as a value, not as silence: it has to be REFUSED, and an absent field cannot be told from a zero one without the pointer.

### `TestEnforcementSwitchesTravelThroughTheTypedEndpoint`

- `dto := completeDTO()`: The switches are only useful if they survive DTO -> Policy -> JSON -> override store -> ParsePolicy. A switch lost anywhere on that path would be saved, echoed back, and enforce anyway.

### `TestAnOmittedEnforceBlockEnforcesEverything`

- `var req policyDTO`: This is the shape that must not be able to turn a safety control off: a body with no "enforce" at all — an older client, a hand-written curl, a truncated request. Plain bools named as DISABLES make the zero value the safe one.

### `TestTheRegistryValidatorAcceptsTheSwitches`

- `validate := adminconfig.RegistryMap[trafficPolicyKey].Validate`: The generic /config editor writes the same key. A validator that did not know the field would refuse the value the typed page stores.

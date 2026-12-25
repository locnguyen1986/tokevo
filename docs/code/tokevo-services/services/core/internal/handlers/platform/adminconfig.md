# tokevo-services/services/core/internal/handlers/platform/adminconfig

## audio.go

A TYPED surface over the audio settings (domain/platform/adminconfig/audio.go): speech (POST /v1/audio/speech) and the Realtime API. The console edits them as one form, so the page never handles thirteen keys one PATCH at a time, and a save is validated whole before any key is stored.

Storage is adminconfig.UpdateEntry, the same override store, audit record, hot-reload publish and validators as the generic /config editor. Every key is hot: handlers/inference/realtime reads the runtime snapshot per request.

### `audioFields`

audioFields map the form's field names to the settings, in AudioKeys order.

### `audioSettingsResponse`

audioSettingsResponse is the whole form: current values, the values a reset returns to, where each value comes from, and what each field accepts.

### `audioField.typed`

typed reads a stored string as the field's JSON type.

### `audioField.encode`

encode spells a submitted JSON value the way config.Config parses it, or answers false when it is not of the field's type.

### `optionalAudioModels`

optionalAudioModels may be empty: clearing one resets its override.

### `Handler.audioSettings`

- `def := entry.EnvValue`: A reset returns to the deployment's environment value, which is the catalog default when the environment sets none.

### `Handler.GetAudioSettings`

GetAudioSettings handles GET /v1/admin/audio-settings.

### `Handler.UpdateAudioSettings`

UpdateAudioSettings handles PUT /v1/admin/audio-settings: the fields sent are stored as admin overrides, the others left as they are. Every field is validated before any is written, so a refused field cannot leave the save half-applied.

- `if value == "" && optionalAudioModels[f.key] {`: An optional model cleared in the form drops its override: the store keeps no empty values, and the deployment's value (empty unless the environment sets one) applies again.

### `Handler.ResetAudioSettings`

ResetAudioSettings handles DELETE /v1/admin/audio-settings/override: every audio setting returns to the deployment's environment value.

## handler.go

### `Handler`

Handler handles HTTP requests for platform settings management.

### `Handler.configStore`

configStore and signIn serve the typed sign-in methods surface (signin_methods.go). configStore is the settings service; signIn is the auth service's internal sign-in API.

### `NewHandler`

NewHandler constructs a new admin config handler.

### `Handler.ListConfigs`

ListConfigs returns all visible platform settings: editable core settings with stored/applied values, plus read-only catalog metadata.

### `Handler.UpdateConfig`

UpdateConfig stores an override for a single setting (source='admin'). Hot-class settings apply online; restart-class settings apply at next boot.

### `errorStatus`

errorStatus classifies a write-path error for the response and the audit record: repository failures carry platformerrors and map to their own HTTP status (an unreachable store is a 500, not an operator mistake); everything else is a validation/registry refusal and stays a 400.

### `Handler.respondError`

respondError writes the classified error. Repository failures go through responses.HandleError, which answers with the sanitized domain message and the error UUID — never the wrapped driver error text. Refusals from validateValue / the registry check answer 400 with their own message, which never echoes the submitted value.

### `Handler.ResetConfig`

ResetConfig clears one override back to the environment value.

### `Handler.ReloadFromEnv`

ReloadFromEnv resets all config entries to source='env'. Hot-class settings revert online; restart-class settings revert at the next core boot.

### `Handler.logAudit`

logAudit records the write with key and reload class only — never the submitted value, which an operator might accidentally paste a secret into. The caller supplies the classified status so an infrastructure failure is recorded as the 5xx it answered with, not as an operator mistake.

## signin_methods.go

A TYPED surface over how people sign in.

Sign-in is split across two services, and this page is where an operator stops needing to know that:

- Google and Microsoft are Keycloak identity providers. Whether they are ENABLED is the realm's business; what core owns is whether their buttons are DRAWN, which is the hot LOGIN_METHODS setting.
- Email and password, sign-in by emailed code and self sign-up are served by tokevo-auth, which keeps its own overrides next to its own data and enforces them on every request.

A save writes whichever halves it touches. The env switches stay the defaults and the deployment's configuration stays the ceiling: a method whose Keycloak client, SMTP or signing secret is missing is reported as not available and cannot be turned on from here. Secrets never pass through.

`admin_second_factor` travels with the other auth switches but does not count as a way to sign in.

The one rule this surface adds is that a save may not leave nobody able to sign in. It cannot know whether a provider button is backed by a working realm, so "at least one method on" is the strongest guard it can honestly give; the page says so.

### `signInConfigStore`

signInConfigStore is the part of the platform settings service this surface uses; the interface lets tests drive it without a database.

### `signInMethodDTO.Kind`

Kind is "identity_provider" (a Keycloak-brokered button) or "tokevo" (served by tokevo-auth).

### `signInMethodDTO.Available`

Available reports whether the switch can be turned on here. A Tokevo method the deployment cannot serve is not available; Reason says what is missing.

### `signInMethodDTO.Source`

Source is "console" when an admin override is in force, "env" when the deployment's own setting is.

### `signInMethodsResponse.AuthReachable`

AuthReachable is false when the auth service did not answer; the Tokevo methods are then shown as unavailable rather than guessed.

### `signInMethodsResponse.Hot`

Hot reports whether a save applies without a restart, read from the registry rather than asserted.

### `signInView`

signInView is everything the response and the planner need.

### `signInChange`

signInChange is a partial update: a nil field is left alone.

### `signInRefusal`

signInRefusal is a save the planner will not make.

### `signInPlan`

signInPlan is what a save will write.

### `signInPlan.IdpChanged`

IdpChanged and IdpValue are the new LOGIN_METHODS value, when it moves.

### `signInPlan.Auth`

Auth holds the Tokevo switches whose value actually changes.

### `planSignInChange`

planSignInChange decides what a save writes, or why it will not.

- `if *t.change && !v.auth.Capable.Get(t.key) {`: Turning a method off is always allowed. Turning one on needs the deployment to be able to serve it.

### `loginMethodsValue`

loginMethodsValue renders the provider buttons as a LOGIN_METHODS value.

### `providerButtons`

providerButtons reads which buttons a LOGIN_METHODS value draws.

### `buttonsOf`

buttonsOf reads which buttons a resolved LOGIN_METHODS list draws. A nil list is the unset default, Google.

### `Handler.signInView`

- `v.google, v.microsoft = buttonsOf(h.loginMethods())`: The buttons in force are what /v1/auth-config serves: the runtime snapshot. The stored row is NOT that value. A setting that was never overridden may have no row at all, which means "the environment decides", so the row is consulted only to learn whether an override exists.

### `Handler.loginMethods`

loginMethods is the provider list in force: the live snapshot when one is published, otherwise the boot configuration.

### `Handler.GetSignInMethods`

GetSignInMethods returns every sign-in method with its state.

### `Handler.UpdateSignInMethods`

UpdateSignInMethods changes some of the switches; the rest are left alone.

- `if len(plan.Auth) > 0 {`: The auth half first: it is the one that can refuse for configuration reasons, and nothing has been written yet if it does.
- `if rbErr := h.restoreAuthOverrides(ctx, previous, mapKeys(plan.Auth), by); rbErr != nil {`: The auth half is already applied. Put it back, so a failed save never leaves a mixed configuration (for example password off while the provider list is unchanged, which could lock people out).

### `Handler.ResetSignInMethods`

ResetSignInMethods removes every console override, so each switch returns to the deployment's own setting.

- `if state, err := h.signIn.Get(ctx); err == nil {`: Remember what is overridden so a failure below can put it back. Not being able to read it is not a reason to refuse: the reset below fails first if the auth service is really unreachable.
- `if _, err := h.signIn.Reset(ctx); err != nil {`: Auth first, and stop if it refuses: nothing has changed yet, so the answer is simply "not reset".

### `Handler.restoreAuthOverrides`

restoreAuthOverrides puts the named switches back to what they were: those that had an override get it back, those that had none lose the one just written.

### `authRefusal`

authRefusal turns an error from the auth service into the answer the console shows: the service's own refusals keep their code, and anything else is an unreachable service.

### `Handler.logSignInAudit`

logSignInAudit records which switches changed and their new on/off value. The values are booleans, so unlike a free-text setting there is nothing in them that could be a pasted secret.

## traffic_policy.go

A TYPED surface over INFERENCE_TRAFFIC_POLICY.

The setting is stored as one JSON string, and the generic /config endpoint can already write it. That is exactly what this exists to avoid: admission limits are a safety control, and asking an operator to hand-edit a JSON blob in a textarea is how a misplaced brace takes rate limiting off entirely. The endpoints below accept and return the policy as structured fields, so the admin page never serialises JSON and a malformed body is a 400 with a field name rather than a parse error against a wall of text.

Storage still goes through adminconfig.UpdateEntry, so this shares the override store, the audit record, the hot-reload publish and the same validator the generic path uses. Nothing here is a second way to write the setting — only a second way to SPELL it.

### `cooldownMaxKey`

The 429 cooldown ceiling travels with the policy because it belongs to the same decision and the same page: the policy says how much traffic a scope may have, and this says how long ONE upstream refusal takes that scope out entirely. An operator shortening a cooldown is almost always doing it while the stale one is holding their traffic down, so it has to be reachable in the same place, in the same save.

It ships at 60 s and is bounded by trafficlimit.MaxCooldown (15 minutes), which Cooldown clamps at, so the page can never offer a value the router would quietly ignore. Shortening it is the direction an incident calls for; lengthening it up to the ceiling is an operator's explicit choice.

### `minCooldownSeconds`

The bound and the default both come from the registry overlay, which is the validator the generic /config editor runs. Restating either number here would let the two surfaces drift into accepting different values for the same setting.

### `limitDTO`

limitDTO mirrors trafficlimit.Limit with pointers, so "field omitted" is distinguishable from "field set to zero" — and zero means UNLIMITED here, so silently defaulting an absent field to it would quietly remove a limit.

### `policyDTO.Enforce`

Plain bools, not pointers, and spelled as DISABLES — so an omitted block means "enforce everything". This is the one shape in which a truncated request cannot take a safety control off.

### `policyDTO.CooldownMaxSeconds`

OPTIONAL, unlike every limit above. A limit omitted would read as zero and zero means unlimited, so silence there is dangerous; a cooldown omitted simply leaves the stored one alone, which is the safe reading and keeps a client that predates this field working unchanged.

### `trafficPolicyResponse.Default`

Default is what a reset restores, so the page can offer "restore defaults" without hard-coding numbers that live in the domain.

### `trafficPolicyResponse.Source`

Source is "admin" when an override is stored, "env" when the deployed environment value is in force.

### `trafficPolicyResponse.Bounds`

Bounds let the form reject a mistyped value before it is submitted; the server enforces the same numbers regardless.

### `trafficPolicyResponse.Hot`

Hot reports whether a save applies without a restart. Read from the registry rather than asserted, so the page cannot promise more than the classification actually delivers.

### `trafficPolicyResponse.CooldownMaxSeconds`

CooldownMaxSeconds bounds how long one upstream 429 parks a provider. Seconds rather than a duration string: the form edits a number, and a free-text "15m" is the kind of field that accepts "15" and means minutes to the reader and seconds to the parser.

### `trafficPolicyBounds.MinCooldownSeconds`

The cooldown bounds are in seconds, matching the field they bound. The minimum is not zero: the router parks a refused scope for at least a second whatever it is told.

### `isHot`

isHot reports whether a save applies without a core restart.

Read from the REGISTRY, not from a stored entry: Reload is a computed field that only the list path decorates, so an entry returned by GetEntry/ UpdateEntry carries the zero value and would make every save claim it needs a restart. The registry is where the classification actually lives.

BOTH keys must be hot. One Save writes both, so claiming "applies live" when only the policy does would be a promise the cooldown half does not keep.

### `parseCooldownSeconds`

parseCooldownSeconds reads the stored duration. An unset value means the shipped default, exactly as an unset policy means the shipped policy.

### `validateCooldownSeconds`

validateCooldownSeconds is the same rule the registry validator applies, so the typed page and the generic /config editor refuse the same values.

### `limitDTO.toLimit`

toLimit requires every field. An omitted one is NOT treated as zero, because zero means unlimited: a client that forgot to send "rpm" would otherwise remove that scope's request limit and get a 200 saying so. Since the page always renders all three inputs, a missing field is a malformed request, and saying which field is missing is more useful than silently disabling a control.

### `Handler.GetTrafficPolicy`

GetTrafficPolicy returns the policy in force, with the defaults and the bounds the form needs.

- `policy, err := trafficlimit.ParsePolicy(raw)`: ParsePolicy fills every unset field from the defaults, so the response is always a COMPLETE policy — the form never has to decide what a missing scope means.
- `source := "env"`: "admin" if EITHER key is overridden: the page offers one "remove override" control, and reporting "env" while one of the two is stored would hide the control that clears it.

### `Handler.UpdateTrafficPolicy`

UpdateTrafficPolicy stores the policy as an admin override.

The body is validated by round-tripping it through the same parser the admission path uses: serialise, then ParsePolicy. A structured body that cannot survive that is refused before anything is stored, so the value in the override store is always one trafficlimit can serve.

- `if req.CooldownMaxSeconds != nil {`: Validated BEFORE either key is written. These are two stores under one Save, so a cooldown rejected after the policy landed would leave the operator looking at a 400 over a page that had already half-applied.
- `cooldown := defaultCooldownMaxSeconds`: Stored as a duration string because that is what config.Config parses off the environment; seconds are the wire and form unit only.

### `Handler.ResetTrafficPolicy`

ResetTrafficPolicy drops the override, restoring the deployed environment value (which may itself be empty, meaning the defaults).

BOTH keys are reset. The page presents one "restore defaults" control over what the operator reads as one setting; leaving the cooldown override behind would hand back a page that says "env" while a stored value is still parking providers.

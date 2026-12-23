# tokevo-services/services/core/internal/domain/platform/adminconfig

## audio.go

### `KeySpeechEnabled`

The audio settings: speech (POST /v1/audio/speech), the Realtime surface and its transcription default. All are hot — handlers/inference/realtime reads them per request or per session from config.Runtime() — and the typed endpoint (handlers/platform/adminconfig/audio.go) edits them as one form, so the keys and bounds are defined once, here.

### `AudioKeys`

AudioKeys is every audio setting, in the order the console shows them.

### `SpeechVoices`

SpeechVoices are the OpenAI Realtime voices a speech request may name.

### `SpeechFormats`

SpeechFormats are the response formats speech serves: what a Realtime model emits (24 kHz 16-bit PCM), raw or in a WAV container. Compressed formats would need an encoder core does not carry.

### `IntBound`

IntBound is the range an integer audio setting accepts.

### `AudioIntBounds`

AudioIntBounds are the integer settings' ranges, shared by the registry's validation and the typed endpoint's.

- `KeySpeechMaxInputChars: {1, 4096},`: OpenAI's own input limit
- `KeyRealtimeMaxSessionSeconds:  {60, 3600},`: OpenAI ends a Realtime session at 60 minutes.
- `KeyRealtimeOutputCap:         {64, 4096},`: 4096 is the most one Realtime response may produce.

### `audioModel`

audioModel validates a catalog model id; required ones may not be empty. Whether the model exists and is priced is checked where it is used (a request for an unknown default is answered 404), since the catalog changes independently of this setting.

## config_apply.go

### `applyToConfig`

applyToConfig overrides the config.Config field whose `env` struct tag matches key with value, parsed into the field's kind. Only keys present in the Registry are applied; keys with no matching env-tagged field are ignored.

Resolving the field from the existing `env` tag — rather than a hand- maintained key->setter map — means a newly registered key applies automatically, and there is no separate setter to forget.

Malformed numeric / bool / duration values are left at the existing (env-derived) value rather than being zeroed.

- `if key == "LOGIN_METHODS" {`: LOGIN_METHODS is applied through the same parser boot uses. A plain comma split would keep " Microsoft ", repeats and capitals that the validator accepted, so the live list would differ from what the same value produces at boot, and clients matching exact names would drop the entries.

### `envField`

envField returns the addressable config.Config field whose `env` tag name (ignoring options like ",notEmpty") equals key.

It scans only top-level fields; env-tagged fields nested inside sub-structs (e.g. AutomationConfig) are not resolved. No Registry key maps to a nested field today, and TestEveryRegistryKeyIsApplicable fails if one ever does — add recursion here if a nested key needs to become admin-configurable.

### `setField`

setField parses value into field's kind. Parse failures are no-ops so a bad override never clobbers a good value with a zero.

- `field.SetString(strings.TrimSpace(value))`: Same discipline as the numeric/bool branches: validation checks the trimmed form (including Options membership), so apply the trimmed form too — otherwise a stored value with stray whitespace would pass validation yet land untrimmed in the live config.
- `if f, err := strconv.ParseFloat(strings.TrimSpace(value), 32); err == nil {`: bitSize must match the field width: parsing a float32 field at bitSize 64 would let an out-of-float32-range value silently become ±Inf. ParseFloat(..., 32) returns ErrRange for those, so they are left unchanged like any other bad parse.
- `field.Set(reflect.ValueOf(splitCSV(value)))`: An empty/whitespace value yields an empty slice — an explicit "clear the list", not a no-op (unlike the numeric/bool cases).
- `}`: values not listed above need no handling here

## entity.go

### `ConfigSource`

ConfigSource indicates where the active value comes from.

### `ConfigStatus`

ConfigStatus describes the health of a config entry for admin display.

### `StatusSynced`

- `StatusSynced     ConfigStatus = "synced"`: source=env, has value

### `StatusMissing`

- `StatusMissing    ConfigStatus = "missing"`: active value is empty

### `StatusOverridden`

- `StatusOverridden ConfigStatus = "overridden"`: source=admin, differs from env

### `ReloadClass`

ReloadClass says how an admin override reaches the running process.

### `ReloadHot`

ReloadHot settings are applied online through the config.Runtime() snapshot: every consumer reads the snapshot per use.

### `ReloadRestart`

ReloadRestart settings are stored and applied by ApplyOverrides at the next core boot; consumers copy them at construction time.

### `AdminConfigEntry`

AdminConfigEntry is the domain model for a single admin-visible config field. Only the fields present in the admin_config table are persisted; Service through PendingRestart are computed per response from the registry and the live configuration.

### `RegistryEntry`

RegistryEntry describes a single admin-visible config field, projected from the embedded configenv catalog through the hand-maintained overlay (registry_overlay.go). Editable entries are persisted as admin_config rows; read-only entries are served from memory.

### `RegistryEntry.ConfigKey`

- `ConfigKey    string`: legacy reader key for core rows; runtime name for peer services

### `RegistryEntry.IsSensitive`

- `IsSensitive  bool`: always false: sensitive keys never enter the registry

### `RegistryEntry.MaskDisplay`

- `MaskDisplay  bool`: display-mask values that may embed credentials

### `RegistryEntry.Validate`

- `Validate     func(string) error`: optional extra validator from the overlay

### `Registry`

Registry is the editable subset: non-sensitive core settings that admin overrides may change. Built from the configenv catalog at init.

### `ReadOnlyRegistry`

ReadOnlyRegistry is the visible-but-immutable remainder: boot-structural core settings plus every peer service's non-sensitive catalog entries.

### `RegistryMap`

RegistryMap provides O(1) lookup of EDITABLE entries by config key.

### `PeerServices`

PeerServices names every non-core service that owns at least one editable entry. The internal runtime-config endpoint answers only for these, so an unknown or not-yet-onboarded service gets a 404 instead of an empty settings map that a poller would apply as "all overrides cleared".

### `Repository`

Repository defines persistence operations for admin config entries.

### `Repository.Fingerprint`

Fingerprint changes whenever any row changes; replicas poll it to discover writes made elsewhere.

## peer_delivery.go

### `ErrNotPeerService`

ErrNotPeerService marks a request for a service that owns no admin-editable settings. Callers distinguish it from a store failure: the first is a permanent 404, the second a transient 503 the peer must retry.

### `PeerSnapshot`

PeerSnapshot is the runtime-config payload one peer service polls from core.

Settings carries ONLY keys with a stored admin override, keyed by runtime name. A key the operator has not touched is deliberately absent rather than present with a catalog default: the peer must keep resolving it from its own environment, which core cannot see. "Absent" therefore means "you decide", and the peer's re-apply is a total replacement of the override set — a key that disappears from one poll to the next has been reset, and the peer reverts it to its own environment value.

### `Service.PeerSnapshot`

PeerSnapshot builds the delivery payload for one peer service.

A stored value that no longer validates (registry narrowed, or a direct DB edit) is dropped from the payload and logged rather than failing the whole response: one bad row must not strand every other override at the peer.

### `peerFingerprint`

peerFingerprint digests the delivered content, not the store.

Repository.Fingerprint moves whenever ANY row changes, including a core-only edit that no peer cares about; using it here would make every gateway re-apply its traffic plane on an unrelated write. A content digest changes exactly when what this service receives changes, so an unchanged digest is a real "nothing to do".

- `fmt.Fprintf(h, "%d:%s=%d:%s\n", len(k), k, len(settings[k]), settings[k])`: Length-prefixed so no value can forge a different key/value split.

## registry_build.go

### `classExcluded`

- `classExcluded keyClass = "excluded"`: sensitive/forbidden/retired: never returned

### `classHidden`

- `classHidden   keyClass = "hidden"`: security/financial policy: never returned

### `classReadOnly`

- `classReadOnly keyClass = "readonly"`: visible metadata, never writable

### `classEditable`

- `classEditable keyClass = "editable"`: writable; hot or restart per hotKeys

### `classifyCore`

classifyCore places one core catalog key into a class. Exact names beat prefixes so a name listed as read-only (TOKEVO_BILLING_URL) escapes a hidden prefix (TOKEVO_BILLING_), and an editable exception (MEDIA_S3_URL_ENABLED) escapes a read-only prefix (MEDIA_S3_).

The fall-through default is editable ON PURPOSE, and it is not the safety mechanism: TestCoreCatalogClassificationIsPinned pins the class of every exposable core catalog key, so a newly added key FAILS CI until an engineer classifies it there — "editable by accident" cannot reach a release. The permissive default merely decides what the reviewer of that failing test sees as the rules' proposal.

### `buildRegistry`

buildRegistry projects the embedded configenv catalog through the overlay into the editable Registry and the visible read-only list. It runs once at init; the catalog is embedded in the binary, so this cannot fail at runtime on deployed configuration.

- `entry.ConfigKey = e.Runtime`: Core cannot see another binary's environment, so a peer key is keyed by the unique runtime name and is metadata only — unless peerEditable claims it, in which case core stores the override and the owning service polls it over the internal runtime-config endpoint (rule 5's exception; see registry_peer.go).
- `}`: values not listed above need no handling here
- `if a.Service == "core" {`: core first, then peers alphabetically

## registry_overlay.go

This file is the hand-maintained overlay on top of the embedded configenv catalog: classification rules deciding which settings the platform-settings API exposes (and how), plus per-key display metadata, select-box options and extra validators. The catalog (services/contract/configenv/catalog.json) remains the source of truth for existence, type, default and sensitivity; this overlay only narrows and annotates it. registry_build_test.go pins the resulting classification of every core key, so a catalog addition fails tests until it is consciously triaged here.

Classification rules, evaluated in order (first match wins):

1. excluded  — sensitive, forbidden or retired keys: never returned.
2. editable exception — explicitly editable despite a read-only prefix.
3. hidden    — security/financial policy. The configuration contract makes these deployment-owned, and R7 forbids giving the authorization wall a runtime knob. Never returned, never writable.
4. read-only — boot-structural, topology, build identity and observability wiring: visible with catalog metadata, never writable.
5. non-core services — visible read-only metadata (core cannot see their environment); editing them needs a delivery path that does not exist.
6. remainder — editable; applied online when on the hot list, otherwise stored and applied at the next core boot.

### `hiddenNames`

hiddenNames are individually hidden core keys (rule 3).

- `"ADMIN_BYPASS":                true,`: dev-only admin bypass — never operator-adjustable
- `"INTERNAL_EMAIL":              true,`: authorization gate on internal surfaces
- `"WORKSPACE_ORGANIZATION":      true,`: deployment-owned single-workspace authorization boundary
- `"ADMIN_IMPERSONATION_ENABLED": true,`: audited security control, deployment-owned
- `"TOKEVO_GITHUB_APP_ID":            true,`: GitHub app identity / authorization bindings.

### `hiddenPrefixes`

hiddenPrefixes hide whole families of security/financial keys (rule 3).

- `"TOKEVO_BILLING_",`: financial policy; TOKEVO_BILLING_URL is rescued below

### `readonlyNames`

readonlyNames are individually read-only core keys (rule 4). Names listed here escape a later hidden prefix on purpose (e.g. TOKEVO_BILLING_URL is topology, not financial policy) because readonlyNames is checked first.

- `"CATALOG_SYNC_MODE": true,`: What provider sync writes. Switching to inbox mode is a deployment step ordered with the offerings backfill, so it is shown, not edited, and read only at startup.
- `"PRICE_SOURCE": true,`: Where inference reads a price from. The cutover is ordered with the offerings backfill and refused at boot by its preflight, so it is shown, not edited, and read only at startup.
- `"TOKEVO_CLAUDE_POOL_ALLOWED_HOSTS": true,`: Egress allowlists stay deployment-owned; showing them is still useful.
- `"TOKEVO_BYOK_ALLOW_ENDPOINT_OVERRIDE": true,`: Where organizations' own provider keys are sent: a stub override exists for local runs only, and must never become a console edit.
- `"CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS": true,`: Lets organization capture buckets reach http and private addresses (local MinIO); a console toggle would switch the SSRF guard off.
- `"TOKEVO_INSIGHTS_SUMMARY_BASE_URL": true,`: Insights prompt summaries call one OpenAI-compatible endpoint; where it lives is deployment topology, while the model and cadence beside it stay editable.
- `"REFERENCE_PRICES_URL": true,`: An address core itself fetches: deployment configuration.
- `"TOKEVO_NOTIFICATION_APP_URL":          true,`: Notification email transport and the link base in alerts are topology: changing them from a console would reroute customer email.
- `"MEDIA_STORAGE_BACKEND":        true,`: Storage/topology bound at boot.
- `"CAPTURE_LOCAL_STORAGE_PATH": true,`: Local-disk capture storage (single host, Tokevo Lite): which disk holds the platform capture objects is fixed at boot and recorded as the owning backend, so a console edit could only strand data.
- `"BILLING_UI_DISABLED": true,`: Whether this deployment ships a billing service is packaging, decided with TOKEVO_BILLING_URL at deploy time; the apps read it per request.
- `"INFERENCE_DIALECT_REFUSALS": true,`: Legacy log aliases: the canonical editable pair is LOG_LEVEL/LOG_FORMAT. Switches a frozen route's refusal bodies to its own dialect (B3): a public wire-shape change that goes through deployment review, not a console edit, and an unknown route name fails boot (config.Load).

### `readonlyPrefixes`

readonlyPrefixes make whole families read-only (rule 4).

### `editableExceptions`

editableExceptions are editable despite matching a read-only prefix (rule 2).

### `hotKeys`

hotKeys apply online through the config.Runtime() snapshot: every consumer of these settings reads the snapshot per use rather than a boot-time copy. Promoting a key to this list REQUIRES migrating its consumption call sites first — a hot label on a boot-copied setting would lie to the operator.

- `"LOGIN_METHODS": true,`: The identity-provider buttons on the sign-in page. GET /v1/auth-config reads the runtime snapshot per request, so this label is honest.
- `"INFERENCE_TRAFFIC_POLICY": true,`: Admission limits. trafficlimit.Service reads the policy per bucket from the runtime snapshot (infra.livePolicy), so this label is honest; it was read-only while the policy was value-copied at construction.
- `"INFERENCE_COOLDOWN_MAX": true,`: The 429 cooldown ceiling. InferenceProvider resolves it per refusal (inference.runtimeCooldownMax) rather than at construction, which is what makes this label honest — and what lets an operator shorten a cooldown while the stale one is still holding their own traffic down.
- `"STREAM_KEEPALIVE_INTERVAL": true,`: Stream keep-alives, the stream idle timeout and the early-commit window. InferenceProvider reads all three per forward (inference.runtimeStream\*), so an operator can switch either behaviour off while streams misbehave.
- `KeySpeechEnabled:              true,`: Audio (audio.go). handlers/inference/realtime reads every one of them from the runtime snapshot: speech per request, Realtime per session (a session keeps the limits it opened with) and per admission (the caps).

### `maskedDisplay`

maskedDisplay keys are catalog-non-sensitive but may carry embedded credentials in some deployments (e.g. redis://:password@host); their values are masked in API responses.

### `MinInferenceCooldown`

Bounds on INFERENCE_COOLDOWN_MAX, exported because the typed traffic-limits endpoint enforces the SAME numbers and two copies would drift.

They are the domain's own clamps, not a second opinion: trafficlimit.Cooldown brings any duration back inside [MinCooldown, MaxCooldown] before it is stored, so a larger number accepted here would be a value the operator saved, the page echoed back, and the service quietly ignored.

The shipped default is 60 s, well under the 15-minute MaxCooldown ceiling: one upstream 429 used to park a model for up to 15 minutes of instant refusals for every caller. An operator can shorten it further, or lengthen it up to the ceiling for an upstream whose Retry-After is honest.

### `overlay`

overlay carries curated display metadata and per-key extra validation. Validators never echo the input, which might accidentally contain a secret.

- `Validate: func(value string) error {`: The same parser the admission path uses, so a value the API accepts is one trafficlimit can serve — including its ceilings, which exist to catch a mistyped extra zero now that this is editable online.
- `return fmt.Errorf("setting must be at least %s", MinInferenceCooldown)`: Zero is refused rather than rounded up: it reads as "no cooldown", and the value the service would actually use is one second, so accepting it would mean the stored setting and the enforced one disagree.

### `streamSetting`

streamSetting accepts 0 (off) or a duration inside [lo, hi]: the same bounds the inference provider clamps to, so a saved value is the one it uses. All three settings apply on the next forward, which is why a mistyped value is refused rather than stored.

### `categoryPrefixes`

categoryPrefixes derives a display category for keys the overlay does not name. Longest prefix wins; unmatched keys land in "General".

## registry_peer.go

This file is rule 5's exception: the bounded set of settings owned by a PEER service that the platform console may nonetheless edit.

Core cannot see another binary's environment, so a peer key can never be applied to core's own config.Config — it is stored as an override and delivered over GET /v1/internal/runtime-config/\<service>, which the peer polls and republishes into its own runtime. That makes the delivery path, not the registry, the thing that decides whether a peer key can be hot: a key belongs here only once its consumer reads the delivered snapshot per use rather than a boot-time copy. A hot label on a boot-copied setting would lie to the operator, exactly as it would for core (rule 6).

These entries are keyed by the catalog RUNTIME name (TOKEVO_GATEWAY_…), which is what buildRegistry uses as the ConfigKey for a non-core entry and what the delivery endpoint returns. The core-key overlay maps cannot be reused: TestOverlayReferencesExistingKeys pins every name in them to a core catalog key.

### `nonNegativeRate`

nonNegativeRate validates a requests-per-minute setting. Zero is deliberately legal: the gateway reads RPM 0 as "this dimension is off", which is a real thing an operator may want for one dimension while leaving the others enforcing. Negative values are rejected here rather than silently clamped so the operator sees the refusal — the generic int validator in validation.go accepts them.

### `positiveCeiling`

positiveCeiling validates a concurrency ceiling, where — unlike an RPM — zero is NOT "unbounded". The gateway's normalize() rewrites a non-positive inflight ceiling to its built-in default (2000 global, 500 inference), so saving 0 here would not remove the limit; it would quietly restore the default while the console showed 0. Refusing is the only answer that leaves the operator with an accurate picture. To actually raise the ceiling, set a large number.

### `peerEditable`

peerEditable promotes peer catalog keys from read-only metadata to editable. Every key here MUST exist in the catalog for its service; a peer-service pinning test in registry_build_test.go fails on a name that does not.

## service.go

### `Service`

Service manages admin-configurable config overrides.

### `Service.SyncFromConfig`

SyncFromConfig records resolved non-secret startup defaults in env_value. It never overwrites existing admin overrides (source='admin'). Called during DataInitializer.Install() after DB is ready.

- `if cfg := config.Pristine(); cfg != nil && reg.Service == "core" {`: A peer-service key has no env_value core could record: core cannot read another binary's environment. The row is still written, so the key is listable and overridable; its baseline is the catalog default carried in RegistryEntry.DefaultValue, not a value core invented.

### `ErrSnapshotNotPublished`

ErrSnapshotNotPublished marks a RebuildSnapshot outcome in which NO new snapshot was published — the previous snapshot (or the boot config) remains in effect. Callers that track the store fingerprint must NOT advance it on this error, so the missed change is retried.

### `Service.ApplyOverrides`

ApplyOverrides reads all entries where source='admin' and applies them to cfg. Called after SyncFromConfig and before application.Start(): this is the restart-class application path, mutating the boot config before wiring.

### `applyStoredOverrides`

applyStoredOverrides applies every valid stored admin override to cfg and reports the rejected ones. Shared by the boot path (ApplyOverrides) and the online rebuild path (RebuildSnapshot).

- `if reg.Service != "core" {`: Peer-service overrides are delivered to their owning binary over the internal runtime-config endpoint; they are not core settings and must never be matched against core's own env tags. Skipping before validateValue also keeps a peer key that happens to share a core tag name from writing itself into core's Config.
- `if err := validateValue(e.ConfigKey, e.ConfigValue); err != nil {`: No empty-value skip here: the API refuses empty overrides, so an empty admin row means a direct DB edit or legacy data. Letting it fall through to validateValue reports it in the rejection list instead of leaving the UI's "override" badge and the live runtime silently disagreeing.

### `Service.RebuildSnapshot`

RebuildSnapshot recomputes the runtime configuration snapshot from the pristine baseline plus every currently valid admin override, and publishes it for config.Runtime() readers. Restart-class overrides are included too — harmless, because only hot-key call sites read the snapshot, and it makes promoting a key to hot a call-site-only change.

When the store cannot be read, NOTHING is published and the error wraps ErrSnapshotNotPublished: publishing the pristine baseline on a transient read failure would silently revert every hot override process-wide, which is strictly worse than serving the last good snapshot. Per-key validation rejections do not block the rebuild — the valid overrides are published and the rejections are reported.

### `Service.List`

List returns every visible entry: editable rows from the store, then read-only registry entries served from memory, all with computed metadata.

- `if e.IsSensitive {`: Deliberate belt-and-braces: registry construction excludes every sensitive key (asserted by TestRegistryExposesNoForbiddenOrSensitiveKey), so this branch is dead today. It stays so that a future relaxation of that invariant masks by default instead of leaking by default.

### `Service.decorate`

decorate fills the computed (non-persisted) fields of an editable entry.

- `e.Category = reg.Category`: Ensure display metadata tracks the registry even for rows written before a category/description change.
- `applied = e.ConfigValue`: The applied value of a peer key is whatever core is publishing for it — core cannot observe what the peer actually resolved. With no override core publishes nothing, so "applied" is honestly unknown rather than the catalog default.

### `pendingRestart`

pendingRestart reports whether the next boot would run a restart-class core setting with a different value: the stored override or, once that is reset, the environment value.

### `valuesEquivalent`

valuesEquivalent compares a stored override with an applied value under the key's declared type: "300s" and "5m0s" are the same duration, "TRUE" and "true" the same bool. The applied side comes from fmt.Sprint of the Config field, so its lexeme rarely matches the operator's spelling byte-for-byte.

### `Service.readOnlyEntry`

readOnlyEntry synthesizes the response row for a read-only registry entry. Core rows show the live boot value; peer-service rows carry metadata only, because core cannot see another binary's environment.

### `Service.GetEntry`

GetEntry returns a single config entry without masking.

### `Service.GetValue`

GetValue returns the active config value for a key or an empty string when unset.

### `computeStatus`

computeStatus determines the display status of a config entry.

reg decides what an empty value MEANS. For a core key an empty value is a gap — core resolved nothing for a setting it owns. For a peer key it is the normal resting state: no override stored, the owning binary is running its own environment, and core has nothing to report. Calling that "missing" would flag every unmodified peer row as a problem.

### `Service.UpdateEntry`

UpdateEntry validates and stores an override (source='admin'), rebuilds the runtime snapshot, and returns the decorated entry.

- `value = strings.TrimSpace(value)`: Canonicalize once at the write boundary: the stored value, the value validation checks and the value the applier writes are the same string.

### `Service.rebuildAfterWrite`

rebuildAfterWrite refreshes the runtime snapshot after a durable write and only logs problems: the write already happened, so failing the response would misreport a success as an error. A not-published rebuild (transient store failure) is healed by the poller — the write changed the fingerprint, and the poller does not advance its fingerprint past a failed rebuild. A rejection report concerns some OTHER stored override; this write's value was validated before the upsert.

### `Service.ResetEntry`

ResetEntry clears one override back to the environment value, rebuilds the snapshot, and returns the decorated entry.

- `existing, err := s.repo.GetByKey(ctx, key)`: Check existence BEFORE writing: resetting a key with no stored row is an operator-visible precondition failure, not a reason to run a no-op UPDATE plus a pointless snapshot rebuild and then report an internal storage condition.

### `Service.ReloadFromEnv`

ReloadFromEnv resets all entries to source='env' and config_value=env_value, then rebuilds the snapshot so hot settings revert online. Restart-class settings revert at the next boot. Like every write path, a rebuild problem after the durable reset is logged, not returned.

### `Service.Fingerprint`

Fingerprint exposes the repository change fingerprint for the poll loop.

### `MaskValue`

MaskValue returns first 4 chars + "..." + last char for display.

## validation.go

### `validateValue`

validateValue checks a candidate override against the registry entry's declared type, options and overlay validator. It never echoes the input, which might accidentally contain a secret, and it rejects non-editable and unknown keys outright.

- `if trimmed == "" {`: "Set to empty" is deliberately not expressible through an override: clearing a setting is the reset path (source='env'). Refusing here makes that contract explicit at the API instead of relying on the UI's submit guard; a legacy empty row that reaches the store anyway is reported in the apply loop's rejection list, never applied.
- `default:`: length/control checks above suffice
- `return reg.Validate(trimmed)`: The hook sees the same canonical (trimmed) form every generic rule above checked, so whitespace can never make the two disagree.

### `ValidateValue`

ValidateValue checks value for key as UpdateEntry would, without storing it: a typed surface that writes several keys in one save validates them all first, so a later key's refusal cannot leave the save half-applied.

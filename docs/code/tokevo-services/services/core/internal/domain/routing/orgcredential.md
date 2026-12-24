# tokevo-services/services/core/internal/domain/routing/orgcredential

## entity.go

Package orgcredential is "bring your own key" (BYOK): an organization's own provider credentials, the alias-template mapping from Tokevo model ids to the ids that credential's upstream expects, the internal prices the owner manages, and the per-request route that serves a model through that key.

The money rule the package exists to keep: a request an organization's own key served is METERED (at the internal price, which analytics, Insights and budgets read) but NOT CHARGED — the upstream bills the organization directly. A request that fell back to Tokevo capacity after the org key failed is an ordinary platform request and is charged at list price.

Secrets are request-scoped plaintext only on the way to one upstream call; at rest they are ciphertext under the Claude Pool cipher with an AAD that binds them to their organization and row, and no read path returns them.

### `KindAnthropic`

Provider kinds a key can be added for.

### `StatusActive`

Credential statuses. invalid is set by the request path (a 401, an undecryptable secret) and cleared by a rotation; disabled is an admin's.

### `AccessVerified`

Model access, as discovery or the request path last saw it.

### `PrecedenceOrgFirst`

Routing precedence per organization.

PrecedenceOrgFirst serves through the org key and falls back to Tokevo capacity once, at list price, when the key cannot serve.

### `PrecedenceOrgOnly`

PrecedenceOrgOnly never falls back: a key that cannot serve is a 503.

### `PrecedencePlatformFirst`

PrecedencePlatformFirst serves through Tokevo and uses the org key only for a model Tokevo has no route for.

### `EventCreated`

Event kinds on a credential's feed.

### `Dialect`

Dialect is the wire shape a request arrives in; a kind serves only the dialects its official API speaks.

### `ErrFeatureDisabled`

Errors the handlers map onto HTTP answers.

### `ErrNoServableKey`

ErrNoServableKey: the organization's keys map the model but none can serve it now, and its settings forbid serving it on Tokevo instead.

### `InputError`

InputError is a validation failure with a message safe to show the caller.

### `Credential`

Credential is one organization key. Ciphertext never leaves this package and the repository; the API projection carries SecretHint only.

### `Credential.UpstreamHeaders`

UpstreamHeaders are extra headers sent with this key, and only this key, on every call to its template endpoint (e.g. anthropic-workspace-id). Canonical names, validated by credentialsource.NormalizeUpstreamHeaders; configuration, not secrets, so the API returns them.

### `Model`

Model is one alias-template mapping on a credential.

### `Event`

Event is one entry on a credential's feed.

### `Settings`

Settings is the organization's BYOK configuration. The zero row (no settings saved) is DefaultSettings.

### `DefaultSettings`

DefaultSettings is what an organization without a settings row gets.

### `Settings.KindAllowed`

KindAllowed reports whether keys of kind may be added and used.

### `Settings.ForbidsFallback`

ForbidsFallback reports whether the settings alone make the organization's keys the only way to serve the models they map: "Your key only", or the platform's fallback switch off. A pinned key does the same for its kind.

### `BudgetSplitLine`

BudgetSplitLine is one budget's current window, split by who served it.

### `PriceOverride`

PriceOverride is the owner's internal price for one catalog model.

### `PriceSourceList`

Price sources as the API names them; "list" is the absence of an override.

### `ListPrice`

ListPrice is the platform's list price for a catalog model and its limits.

### `RouteCandidate`

RouteCandidate is one key that could serve a model, with its mapping.

### `MemberUsageRow`

MemberUsageRow is one member's metered traffic in a window.

### `MemberUsageRow.Agent`

Agent marks an organization's agent rather than a person; AgentName is then its name (agents have no email).

### `UsageRow`

UsageRow is one aggregate the usage split reads from token_usage.

### `UsageRow.Source`

- `Source       string`: tokevo | org_key | org_key_fallback

### `OrgSummary`

OrgSummary is one organization's line in the platform console.

### `Repository`

Repository persists the package on PostgreSQL (infra/database/repository/ orgcredentialrepo).

### `Repository.UpdateSettings`

UpdateSettings writes the fields of in that are set, and never the secret: a rotation running at the same time must not be undone.

### `Repository.RotateSecret`

RotateSecret writes the secret columns of c, clears the last error and re-enables an invalid key. It leaves the settings UpdateSettings owns.

### `Repository.ListForRekey`

ListForRekey is up to limit stored keys sealed under a key id other than current but one this server can still open.

### `Repository.UpdateCiphertext`

UpdateCiphertext re-seals the secret of a key read as previous. It answers false and changes nothing when the stored secret is no longer that one.

### `Repository.ActiveCredentialsAfter`

ActiveCredentialsAfter is up to limit active keys, across organizations, with an id above afterID, by id.

### `Repository.PlatformRoutable`

PlatformRoutable is the subset of ids an active Tokevo provider serves.

### `Repository.StrictOrganizations`

StrictOrganizations lists the organizations with BYOK on and a stored key that must not fall back: precedence org_only, the platform's fallback switch off, or a pinned key.

### `Repository.BudgetSplit`

BudgetSplit is, for each of the organization's shared organization and team budgets, its current window and how much of its used cost the organization's own keys served.

### `Repository.CountCredentials`

CountCredentials counts the organization's stored (non-deleted) keys, whatever their status.

### `Repository.RouteCandidates`

RouteCandidates is every stored key's enabled mapping for the model, whatever the key's status, in routing order (sort_order, then id).

### `Repository.MarkInvalid`

MarkInvalid disables an active key whose stored secret is still ciphertext, the one the provider refused.

### `Repository.MemberUsage`

MemberUsage is the organization's top members by metered cost in the window, with how many of their requests its own keys served.

### `Cipher`

Cipher is the at-rest cipher (infra/claudepool.Cipher satisfies it).

### `FeatureChecker`

FeatureChecker answers whether an organization has a feature on (organization.Service satisfies it).

## maintenance.go

Background upkeep for stored keys (jobs.BYOKMaintenanceJob): re-sealing secrets under the current encryption key, and a daily re-check that each active key still reaches the models it maps.

### `KeyRotator`

KeyRotator is the part of the cipher Rekey needs beyond Cipher (the Claude Pool cipher has it).

### `Service.Rekey`

Rekey re-encrypts up to limit keys that are not under the current encryption key, so a previous key can be retired after a rotation. A key it cannot open is left as it is and logged: a background sweep with no request behind it must not disable keys because this server is misconfigured.

- `continue`: rotated or deleted since the batch was read

### `Service.Reverify`

Reverify re-checks up to limit active keys with an id above afterID and returns the last id it looked at (0 when the pass is complete). For each key it lists the account's models: a rejected key (401) is disabled exactly as on the request path. Otherwise each enabled mapping is probed again, free of charge: a model the account can no longer use stops serving from the key, and a verified one records when it was last seen working.

### `Service.reverifyOne`

- `return`: this server's configuration; the request path records it
- `return`: anything else says nothing about the key

## prices.go

Internal prices apply ONLY to requests the organization's own keys serve. A request Tokevo serves — including a fallback after the org key failed — is always priced at Tokevo's list price, so an organization can never lower what Tokevo charges it by editing a price here.

### `ServedBy`

ServedBy names a key that serves a model.

### `PriceRow`

PriceRow is one line of the Models & prices tab.

### `PriceKPIs`

PriceKPIs are the tab's tiles.

### `Service.Prices`

Prices lists every model the org's keys serve with its list and internal price.

### `PriceInput`

PriceInput is an owner's edit of one model's price.

### `Preview`

Preview is what a price would have done to the last seven days.

### `Service.PreviewPrice`

PreviewPrice evaluates an edit without saving it.

- `at := internalUSD`: The recorded rows carry list and internal cost, not token counts per line; the preview scales the list value by the ratio of the new price's lines, summed, to the list price's, which is exact for a uniform discount and an estimate for a custom price that moves lines unevenly.

### `Service.SetPrice`

SetPrice saves an internal price as a new version.

### `Service.ClearPrice`

ClearPrice returns a model to Tokevo's list price.

### `Service.BulkDiscount`

BulkDiscount applies one discount to every model the org's keys of a kind (or all kinds) serve.

- `if err := validDiscount(bps); err != nil {`: Checked once here: inside the loop an InputError means "no list price".
- `continue`: no list price to discount; left at its current price

### `MemberModel`

MemberModel is one model a member can see is served by the org's key.

### `MemberModel.FallsBack`

FallsBack says a request for the model is served by Tokevo when its key cannot serve, by the same rule the request path applies: Tokevo has a route for the model, the organization and the platform allow fallback, and no pin on the kind.

### `Service.MemberModels`

MemberModels is the read-only view any member of the org gets.

- `pick := map[string]int{}`: One row per model, from the key that would serve it: the first active one in routing order, else the first key at all (so a model whose keys are all down still shows, with that key's status).
- `routable, err := s.repo.PlatformRoutable(ctx, order)`: A model only the organization's keys serve has nothing to fall back to.

### `pinnedKind`

pinnedKind memoizes PinnedForKind per kind for one listing.

## pricing.go

Internal prices use the catalog's own representation — integer micro-USD per THOUSAND tokens on the four token lines — so a BYOK row is priced by exactly the arithmetic every other row is, and the API speaks the per-million figures people actually read on a provider's price page.

One micro-USD per thousand tokens is $0.001 per million: a per-million figure with more than three decimals cannot be represented and is rounded half-up to it, which the editor shows before saving.

### `Price`

Price is the four token lines per million tokens, as decimal strings.

### `PriceOf`

PriceOf projects catalog lines onto the per-million API shape, each at the rate it is charged at. A missing input or output line reads "0" when the pricing has other token lines; nil means the model carries no token price at all.

### `LinesFromPrice`

LinesFromPrice builds catalog lines from per-million figures (custom prices).

### `DiscountLines`

DiscountLines applies a basis-point discount to every line of the list price, rounding each line half-up to a whole micro-USD per thousand tokens. The result is stored as explicit lines, so a later change to the list price does not move an existing internal price.

### `PricingVersion`

PricingVersion names a set of lines: org-v1-… for an owner's price, list-v1-… for the list price a BYOK row fell back to. It lands on the usage row so history is never re-priced.

## route.go

### `RouteRequest`

RouteRequest asks whether the organization's own key serves a model.

### `RouteRequest.Model`

- `Model   string`: the catalog id after tokevo/auto and alias resolution

### `RouteRequest.PlatformRoutable`

PlatformRoutable says Tokevo has its own route for the model; under platform_first the org key is only used when it does not.

### `RouteRequest.PreferCredentialID`

PreferCredentialID, when set, is tried first: a Responses request that continues (previous_response_id) a response an org key minted must reach the same upstream account, which holds the earlier response.

### `Route`

Route is a resolved org-key route for one request. It carries the plaintext secret, so it is request-scoped and must never be logged or stored.

### `Route.InternalPricing`

InternalPricing is what the row is metered at (the owner's price, else the list price); ListPricing is Tokevo's list price, nil when the model has none.

### `Route.Fallback`

Fallback says the organization's settings let a failure be served by Tokevo capacity instead of answering 503. MayFallBack is the request path's decision for this request: Fallback, a platform route for the model, and no pinned key of the kind (byokroute.Lookup sets it).

### `Route.ciphertext`

- `ciphertext  string`: the stored form of secret

### `Route.Credential`

Credential is the credentialsource value the inference layer forwards with.

### `Route.Provider`

Provider is the synthetic provider row the forward targets: the template's endpoint, the kind's auth header, and a public id no platform row has.

- `Metadata: map[string]string{"capacity_group": "byok-" + r.CredentialPublicID},`: Capacity is scoped to the key: every BYOK org talks to the same official endpoint, and one org's traffic must not count against another's provider bucket.

### `Route.ProviderModel`

ProviderModel is the synthetic provider model the admission prices: the INTERNAL price (so the usage-limit reservation is taken at it) and the catalog's token limits (so the output bound is the model's own).

### `strictRefresh`

strictRefresh is how often the set of organizations whose keys must not fall back is re-read from the database.

### `strictSet`

strictSet is the organizations whose keys must not fall back, kept for the moment a request's own lookup fails. It does not come from traffic: it is read from the database at start (ProvideOrgCredentialService), re-read every strictRefresh by whichever request notices it is due, and at once after a local write; a write that makes the org strict also adds it synchronously (markStrict). A failed re-read keeps the last set, so a database outage does not empty it. Route also updates it from each successful lookup.

### `strictSet.again`

again asks for one more re-read: one was asked for while another ran, and the running one may have read the database before a write committed.

### `strictSet.noted`

noted is what lookups learned while a re-read was in flight; it is applied over that re-read's result, which may predate it.

### `Service.RefreshStrict`

RefreshStrict re-reads the set of strict organizations. A failure keeps the previous set.

### `Service.refreshStrictAsync`

refreshStrictAsync re-reads the set in the background, once at a time. A call while a re-read runs is not dropped: that re-read runs once more.

### `Service.runStrictRefresh`

- `if !s.strict.again.Load() || !s.strict.refreshing.CompareAndSwap(false, true) {`: A call between the last read and the release above found a re-read running and left its turn to it.

### `Service.OrgHasNoKeys`

OrgHasNoKeys reports that Route answers nil for this organization whatever the model: BYOK is off for it, or it has no stored key. The model gate asks it before traffic-guard, to know that an id the platform catalog does not carry cannot be served by the organization's own key either. False means "might route", and is also the answer to a failed lookup.

It reads and fills the same short-lived per-organization cache Route does, so for an organization without keys (almost all of them) it is one map read.

### `Service.keysAbsent`

keysAbsent is the cheap first half of Route: true when the organization has no key Route could use. A failed feature lookup or count is returned, and nothing is cached, so the next request asks again.

- `if v, ok := s.hasKeys.Load(orgID); ok {`: The cheap negative first: an org with no stored key (almost all of them) costs one cached map read per request.
- `if err := s.requireEnabled(ctx, orgID); err != nil {`: A failed feature lookup is not "BYOK off".

### `Service.Route`

Route answers the request path: nil when the org key does not serve this request (feature off, no key, precedence, dialect), a route when it does. Errors are returned only for infrastructure failures, and the request path treats them as "no route" after logging — BYOK must never take a working platform route down with it. The exception is an organization whose keys must not fall back ("Your key only", fallback switched off, or a pinned key; see strictSet): serving it on Tokevo would be the charged fallback those settings forbid, so a failed lookup answers ErrNoServableKey instead.

- `if st.ForbidsFallback() {`: Only added here: a pin of another kind can make the org strict too, so a permissive answer for this model is left to the database re-read.
- `held := ""`: held is the kind of a key that maps this model but cannot serve it now (disabled, invalid, or unreadable here). If no other key serves, the organization's settings decide whether Tokevo may.
- `if held != "" && (!req.PlatformRoutable || !st.AllowFallback || st.Precedence == PrecedenceOrgOnly || s.Pin...`: "Your key only", a pin, or the platform's fallback switch mean the organization's keys are the only way to serve a model they map — also when every one of them is down. Serving it on Tokevo would be the charged fallback those settings exist to prevent. A model only the organization's keys serve has no Tokevo route at all: its answer is the same 503, not a 404 that says the model does not exist.

### `Service.noteStrict`

noteStrict records what a successful lookup learned about the organization.

### `Service.markStrict`

markStrict adds the organization to the strict set synchronously when a local write has made it strict. The re-read the write starts runs in the background, and until it lands a failed lookup would be served and charged on Tokevo, the fallback the write forbids; noteStrict also reaches a re-read already in flight, which may have read the database before the write. Lifting the org is left to the re-read: another pinned key or the other setting may still keep it strict. A successful re-read, or the org's next successful lookup, also drops an org the write did not make strict after all (BYOK off, no stored key).

### `Service.decryptForRoute`

decryptForRoute opens a key for the request path. A failure is usually this server's configuration (a missing or rotated encryption key), not the stored secret: the key is skipped here and the owner told, but it is never disabled in the shared database, or one misconfigured replica would switch off every key it touches. The failure is remembered for a minute per secret version, so a misconfigured server logs and writes once, not on every request.

### `Service.priceRoute`

priceRoute attaches the internal and list price to a route.

### `Service.PinnedForKind`

PinnedForKind reports whether any enabled key of the org for the model's kind is pinned — "always use this key" applies per provider, so a request a different, unpinned key was serving still may not fall back.

- `log.Warn().Err(err).Uint("org_id", orgID).Msg("[byok] cannot read the pinned keys; not falling back")`: Fail closed: a pin exists to stop charged fallback, so an unreadable pin must not allow it.
- `for _, c := range creds {`: A pin holds whatever the pinned key's status: "always use this key" does not lapse into charged fallback when that key goes down.

### `Service.Observe`

Observe records what the upstream said about a route's key.

- `detail := "403 " + upstreamErrorType(errorBody, "permission_error")`: A 403 is about this model (a plan or allow-list), not the key. One can also be about one request (a beta header or tool the account lacks), so the mapping is denied only once the model keeps refusing.
- `detail := "404 " + upstreamErrorType(errorBody, "not_found")`: The account no longer has the model (retired, or never there): only that mapping stops, the key keeps serving its other models, and Tokevo serves this one from now on.
- `_ = s.repo.RecordError(ctx, r.CredentialID, fmt.Sprintf("%d %s", status, upstreamErrorType(errorBody, "upst...`: Never disables: a rate limit or an upstream outage says nothing about the key. The capacity layer parks the account bucket on a 429.

### `deniedAfter`

A model mapping is denied after deniedAfter 403s within deniedWindow on one server; fewer only fail (or fall back) the requests that got them.

### `Service.refusedRepeatedly`

refusedRepeatedly counts a 403 for the key's model and reports whether it is the one that reaches deniedAfter within deniedWindow.

### `providerName`

providerName is the kind as a person writes it ("Anthropic", not "anthropic").

### `Service.autoDisable`

autoDisable disables c unless its secret was replaced after c was read: the provider refused the old secret, not the new one.

### `modelMissing`

modelMissing says a 404 is the provider not having the model (OpenAI's model_not_found, Anthropic's not_found_error), not some other missing thing.

### `upstreamErrorType`

upstreamErrorType reads `error.type` (Anthropic) or `error.code` (OpenAI) out of the head of an error body, without decoding more than it needs.

### `Service.RouteForResponse`

RouteForResponse is the org key a stored Responses object lives behind, for retrieve, delete, cancel and input_items. The object exists only in that upstream account, so there is no fallback: a key that cannot serve now (disabled, invalid, unreadable, or BYOK switched off) answers ErrNoServableKey, a failed lookup is returned as an error, and a deleted key reads as not found (nil).

- `if err := s.requireEnabled(ctx, orgID); err != nil {`: The object lives in the organization's account whatever the feature says: with BYOK off its key cannot be used (503), and a failed feature read is an error, never a missing response (404).

## service.go

### `ProbeResult`

ProbeResult is what one side-effect-free call against a provider showed.

### `Prober`

Prober talks to a provider with a key without generating anything (infra/orgcredential). ListModels is GET {base}/models; CheckModel is a probe that proves the key may use one model (Anthropic count_tokens, OpenAI GET /models/{id}) and returns the access verdict.

headers are the key's configured upstream headers, sent with every probe so a key that needs one (anthropic-workspace-id) is tested as it will serve.

### `Config`

Config is the service's deployment configuration.

### `Config.DefaultFeeBPS`

DefaultFeeBPS is the platform fee on key-served list value for an org that has no explicit fee (TOKEVO_BYOK_FEE_BPS). Recorded, never charged while it is zero.

### `Service`

Service is the BYOK domain service.

### `Service.background`

- `background    func(func())`: runs upkeep off the request; tests run it inline

### `Service.touched`

- `touched       sync.Map`: credentialID → time.Time (last TouchUsed write)

### `Service.undecryptable`

- `undecryptable sync.Map`: "publicID@updatedAt" → time.Time until which decrypt is not retried

### `Service.refusals`

- `refusals   map[string][]time.Time`: "credID:model" → recent 403s (refusedRepeatedly)

### `NewService`

NewService wires the service. A nil cipher leaves reads and routing working for nothing (there can be no stored key without one) and refuses writes with ErrEncryptionUnconfigured.

### `aad`

aad binds a ciphertext to its organization and row, so a row copied to another org, or a ciphertext pasted onto another row, does not decrypt.

### `SecretHint`

SecretHint is the only form of a secret the API returns: the provider's prefix ("sk-ant", "sk-proj") and the last four characters.

### `Service.requireEnabled`

requireEnabled refuses every customer operation while the feature is off.

### `Service.Enabled`

Enabled reports whether the organization has BYOK on.

### `Service.invalidate`

invalidate drops the org's routing caches after a local write, so this replica sees an added or removed key immediately.

- `s.refreshStrictAsync()`: A local write may make the org strict or lift it: re-read the set now rather than wait for the next periodic refresh.

### `Discovery`

Discovery is the Test + template result for a pasted key.

### `ProposedModel`

ProposedModel is one template entry and what the key can do with it.

### `Service.Discover`

Discover probes a pasted key and proposes the template mapping for it. Nothing is stored and nothing is metered.

### `normalizeHeaders`

normalizeHeaders validates a key's upstream headers as an input error.

### `ModelInput`

ModelInput is one mapping the caller chose.

### `CreateInput`

CreateInput is a new key.

### `CreateInput.Models`

Models, when nil, is the template's recommended set among the models the key was verified to reach.

### `CreateInput.UpstreamHeaders`

UpstreamHeaders are sent with this key on every call (and every probe).

### `Service.Create`

Create stores a new key after proving it works.

### `Service.modelsFor`

modelsFor validates the caller's chosen mapping against the catalog and the discovery verdicts, or derives the recommended set.

### `Detail`

Detail is a credential with its mappings and feed.

### `Detail.NewTemplateModels`

NewTemplateModels are the kind's template models the catalog has and this key does not map yet (a newer template, or models left out at setup). They are offered, never applied without the owner.

### `Detail.RotatedAt`

RotatedAt is the key's last rotation; nil when it never was.

### `DetailModel`

DetailModel is a mapping with its traffic and list price.

### `EventView`

EventView is an event with its actor's email.

### `Service.Detail`

Detail reads one credential.

### `ListResult`

ListResult is the Keys tab.

### `ListItem`

ListItem is a credential with its roll-ups.

### `KPIs`

KPIs are the Keys tab's tiles.

### `Service.List`

List reads every key of the organization.

### `UpdateInput`

UpdateInput changes a key's metadata or status.

### `UpdateInput.UpstreamHeaders`

UpstreamHeaders replaces the key's whole header set when non-nil; an empty map clears it. The key is not re-probed: Test does that.

### `Service.Update`

Update changes alias, status (active | disabled), pin, order or upstream headers.

- `changes = append(changes, "upstream headers: "+headerNames(h))`: Names only: the feed is read by every key manager, and a value can be an account identifier.
- `return nil, invalid("an invalid key is re-enabled by rotating it")`: An invalid key is re-enabled by a rotation, which proves the new secret; re-enabling the rejected one would just fail again.

### `Service.Rotate`

Rotate replaces the secret in place after proving the new one, and re-enables a key the request path had disabled.

### `Service.Test`

Test runs the probe against the stored secret.

### `Service.ReplaceModels`

ReplaceModels sets the key's mapping.

- `disc := Discovery{}`: Existing verdicts carry over for an unchanged mapping.

### `Service.Delete`

Delete removes a key. Its use stops with the next request on every replica: the route reads active keys per request.

It works while the feature is off, too: switching BYOK off stops a key serving, and must not leave an organization's third-party secret stored with no way to remove it. The console deletes through the same method.

### `Service.Settings`

Settings reads the organization's settings.

### `Service.UpdatePrecedence`

UpdatePrecedence changes the organization's routing precedence.

- `if st.ForbidsFallback() {`: Switching to or from org_only changes whether the org is strict.

### `PlatformUpdate`

PlatformUpdate is the platform console's edit of an org's BYOK policy.

### `Service.PlatformSettings`

PlatformSettings reads an org's settings and key metadata for the console, whether or not the feature is on.

### `Service.UpdatePlatform`

UpdatePlatform applies the console's edit.

- `if *in.FeeBPS != 0 {`: The column is ready for a fee, but nothing charges one yet: a stored fee that no request pays would tell the console something untrue.
- `if len(in.AllowedKinds) == 0 {`: An empty list would refuse every kind while both UIs read it as "no restriction"; switching BYOK off is the way to allow none.

### `Service.PlatformOrganizations`

PlatformOrganizations is the console's fleet view.

### `Service.decrypt`

decrypt opens a credential's secret, cached per (row, updated_at) so a rotation or delete misses the cache immediately.

### `headerNames`

headerNames lists a header set's names for an event detail, sorted; "none" for an empty set.

## template.go

Templates are the standard mapping a new key gets: which Tokevo catalog ids it serves and the id its upstream expects for each. They reuse our catalog ids — so prices, router tiers, access policies, aliases and `tokevo launch` keep working — and they list dated and undated ids where the catalog carries both, because a client may send either spelling.

A template is versioned config, not data: a new upstream model ships as a new template version, and existing keys are offered it rather than having it applied behind the owner's back.

### `Template`

Template is one provider kind's standard mapping.

### `TemplateModel`

TemplateModel is one entry: a Tokevo catalog id and its upstream id.

### `Template.Speaks`

Speaks reports whether the kind's API serves the dialect.

### `Template.Entry`

Entry returns the template's entry for a catalog id.

### `TemplateFor`

TemplateFor returns the template for a kind.

### `Templates`

Templates lists every template, ordered by kind.

### `Endpoint`

Endpoint is where a kind's requests go and how they authenticate.

### `EndpointConfig`

EndpointConfig is the deployment's endpoint policy. Overrides exist for local and CI runs against a stub upstream; they are honoured only when AllowOverride is set, so a production deployment always sends a customer's key to the template's HTTPS endpoint and never to an internal address.

### `ParseEndpointOverrides`

ParseEndpointOverrides reads "anthropic=http://stub:9877/v1,openai=…".

### `EndpointConfig.EndpointFor`

EndpointFor resolves a kind's endpoint under the policy.

### `ClientDefaults`

ClientDefaults are the model ids the template suggests for coding tools.

### `ClientDefaultsFor`

ClientDefaultsFor picks the template's tool defaults among the ids the key actually serves.

## usage.go

The usage split answers one question for every BYOK surface: of this organization's metered traffic, what did Tokevo serve (and bill at list), what did the organization's own keys serve (metered at the internal price, charged nothing), and what fell back from a failed key to Tokevo.

### `SourceTokevo`

Source labels on the split.

### `UsageSplit`

UsageSplit is GET /v1/admin/active-org/byok/usage.

### `UsageSplit.ByMember`

ByMember is the top members by metered cost, with their key share.

### `MemberLine`

MemberLine is one member's traffic in the window.

### `MemberLine.Name`

Name and PrincipalKind ("agent") label an organization's agent, which has no email. Empty for people.

### `UsageTotals`

UsageTotals are the window's headline figures (decimal strings).

### `SourceLine`

SourceLine is one source (and, for org keys, one key).

### `DayLine`

DayLine is one UTC day.

### `ModelLine`

ModelLine is one model.

### `ModelLine.ServedBy`

- `ServedBy     string`: org_key | tokevo | mixed

### `money`

money is a decimal string exact to a millionth of a dollar: BYOK traffic is often priced in fractions of a cent, and rounding to cents here would make an internal price and its list value read the same.

### `Service.BudgetSplit`

BudgetSplit is the Budgets page's "Tokevo · your keys" line under each shared organization or team budget.

- `key = used`: rows still settling; never show more than the budget counted

### `Service.Usage`

Usage computes the split over the last `days` days (1–90).

- `to := s.now().UTC()`: Whole UTC days, today included, so the daily series adds up to the totals.

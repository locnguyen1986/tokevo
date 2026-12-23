# tokevo-services/services/core/internal/domain/routing/orgcredential: tests

## fakes_test.go

### `memRepo`

memRepo is an in-memory Repository for the domain tests.

### `memRepo.keyOnly`

- `keyOnly   map[string]bool`: models no Tokevo provider serves

### `memRepo.failCount`

- `failCount error`: CountCredentials fails while set

### `memRepo.afterStrict`

afterStrict runs once a StrictOrganizations read has its answer and before it is returned: a write that lands while a re-read is in flight.

### `memRepo.beforeWrite`

beforeWrite runs before the next UpdateSettings or RotateSecret: a write that lands between the service's read and its own write.

### `memRepo.runBeforeWrite`

runBeforeWrite runs a write that lands between a service's read and its own write, once.

### `fakeFeatures`

fakeFeatures turns BYOK on for the listed orgs.

### `fakeProber`

fakeProber lists `listed` for any key starting "good", rejects the rest. With needHeader set it also rejects a probe that does not carry that header, the way an upstream that wants anthropic-workspace-id answers.

### `fakeCipher`

fakeCipher stands in for the Claude Pool cipher (infra, which the domain may not import). Like AES-GCM with associated data, a ciphertext opens only under the AAD it was sealed with, so the domain's binding of a secret to its organization and key is still what the tests exercise.

### `rotatingCipher`

rotatingCipher is fakeCipher with a current key id that can be moved, as after an encryption-key rotation; every earlier id stays readable.

## org_has_no_keys_test.go

### `TestOrgHasNoKeysAgreesWithRoute`

OrgHasNoKeys is what the model gate asks before exempting an unknown model from traffic-guard: it must say "no keys" only when Route would answer nil for every model, and "might" on any doubt.

- `svc.hasKeys.Delete(org)`: the 15 s negative entry would otherwise answer
- `svc.hasKeys.Delete(org)`: A failed count is doubt, not absence, and is not cached.
- `off := NewService(repo, fakeCipher{}, fakeProber{}, fakeFeatures{}, Config{})`: BYOK switched off for the organization: Route answers nil, so no keys.
- `noCipher := NewService(repo, nil, fakeProber{}, fakeFeatures{org: true}, Config{})`: No cipher: no stored key can be read, Route answers nil.

## orgcredential_test.go

### `TestRouteServesTheMappedModelAtTheInternalPrice`

- `if r, _ := svc.Route(ctx, RouteRequest{OrgID: org, Model: "anthropic/claude-sonnet-5", Dialect: DialectChat...`: A dialect the kind does not speak is not routed.
- `_ = repo.UpsertSettings(ctx, Settings{OrganizationID: org, Precedence: PrecedencePlatformFirst, AllowFallba...`: platform_first leaves a platform-routable model on Tokevo.

### `TestObserveDisablesOn401AndDeniesARepeated403`

- `` forbidden := `{"type":"error","error":{"type":"permission_error"}}` ``: One 403 can be about one request (a beta header the account lacks): it fails or falls back that request and leaves the mapping serving.
- `active := StatusActive`: Re-enabling a rejected secret is refused; rotating re-enables it.

### `TestAnUndecryptableKeyIsSkippedNotDisabled`

- `repo.creds[d.Credential.ID].Ciphertext = "not-a-ciphertext"`: As if this server had the wrong encryption key.

### `TestRekeyResealsUnderTheCurrentKey`

- `cipher.current = "v2"`: the operator rotated the encryption key

### `TestReverifyDisablesWhatTheAccountNoLongerReaches`

- `svc.prober.(fakeProber).denied["claude-sonnet-5"] = true`: the plan changed upstream

### `TestBudgetSplitNeverShowsMoreThanTheBudgetCounted`

- `{PolicyID: 2, UsedCostUSD: "1", OrgKeyCostUSD: "3"},`: key rows ahead of the window's settlement

### `TestUsageLabelsAgentMembers`

An organization's agent has no email: its member line carries the agent's name and says it is an agent, so it never reads as a nameless person.

### `flakyFeatures`

flakyFeatures has BYOK on for every org, and fails the lookup while err is set.

### `TestRouteFeatureLookupFailureIsNotBYOKOff`

A failed feature lookup is not "BYOK off": it is returned rather than cached, and an organization whose keys must not fall back is refused rather than served, and charged, on Tokevo.

- `features.err = errors.New("organizations: connection refused")`: Your key first: the error is returned (the request path serves on Tokevo), and nothing is cached, so recovery is immediate.
- `_ = repo.UpsertSettings(ctx, Settings{OrganizationID: org, Precedence: PrecedenceOrgOnly, AllowFallback: tr...`: Your key only: once seen strict, a failed lookup refuses.
- `features.err = nil`: A failed repository read is refused the same way.

### `TestRouteForResponseDistinguishesUnavailableFromGone`

A stored Responses object lives in the organization's account: a failed feature read is an error and BYOK switched off is "key unavailable" — never a missing response. Only a deleted key reads as not found.

- `svc.features = fakeFeatures{}`: BYOK off for every org

### `TestStrictOrganizationsAreKnownWithoutTraffic`

Which organizations must not fall back is read from the database, not learned from traffic: a replica that has never routed for the org (fresh start, a new replica, an idle org) still refuses when the lookup fails, and a failed re-read keeps the last set.

- `fresh := NewService(repo, fakeCipher{}, fakeProber{}, features, Config{})`: A fresh service over the same data: nothing routed yet.
- `repo.failCount = errors.New("credentials: timeout")`: A failed re-read keeps the set.
- `other := org + 1`: An org that is not strict is served on Tokevo when its lookup fails.

### `TestUpdatePrecedenceMakesTheOrgStrictAtOnce`

Switching to Your key only makes the organization strict on this server at once, before any request has been routed under the new setting.

### `TestAStrictWriteDoesNotWaitForTheReRead`

A write that makes the organization strict does so on this server before its background re-read has run: in production that re-read is a goroutine, and one already running skips it.

- `svc.background = func(func()) {}`: the re-read never gets to run

### `TestAStaleReReadKeepsAStrictWrite`

A re-read that read the database before a strict write committed does not take the organization back out, even when the re-read after it fails.

- `repo.failCount = errors.New("credentials: timeout")`: the follow-up re-read fails

### `TestAReReadAskedForWhileOneRunsIsNotDropped`

A re-read asked for while another runs is not dropped: the running one runs again, so a write that lifts strictness is seen without waiting a minute.

### `TestAnEditAndARotationDoNotUndoEachOther`

An edit and a rotation each write only what they change, so whichever commits last leaves the other in place.

### `TestARefusalOfTheOldSecretKeepsTheRotatedKey`

A key rotated while a call with its old secret is in flight stays active: the provider refused the old secret.

### `TestPriceOfShowsCachedInputAtTheRateItIsCharged`

The price list shows what a model without cache lines charges for cached input, and keeps a cache line somebody set to zero.

## upstream_headers_test.go

### `TestCreateProbesWithTheKeysHeadersAndRoutesWithThem`

- `if _, err := svc.Create(ctx, org, nil, CreateInput{Kind: KindAnthropic, Alias: "ws", APIKey: "good-key-ws-0...`: Without the header the upstream refuses the probe, so the key is refused.

### `TestUpdateReplacesAndClearsHeadersAndLogsNamesOnly`

- `if _, err := svc.Update(ctx, org, nil, id, UpdateInput{UpstreamHeaders: &set}); err != nil {`: An update that does not mention headers keeps them.

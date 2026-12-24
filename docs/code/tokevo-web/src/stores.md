# tokevo-web/src/stores

## admin-store.ts

A revoked session surfaces here too: its 401 ends the session.

### `INVALIDATE_KEY`

Keeps the cached permissions (platform-rbac-store) of every open tab in step with changes made in this one, and with changes made elsewhere while a tab was in the background.

### `FOCUS_INTERVAL_MS`

Returning to a tab reads the permissions again at most this often.

### `notifyAdminWriteOccurred`

notifyAdminWriteOccurred must be called from any code path that writes through the centralized RBAC engine. It reads the caller's permissions again here and, through the `storage` event, in every other open tab.

- `}`: Without storage only this tab is told.

## billing-account-store.ts

The self-serve half of the billing screen's state: how this deployment takes a card, the saved cards, and the auto top-up rule.

It is a SEPARATE store from billing-store.ts on purpose. That store is the purchase path, with two thousand lines of double-charge and cross-tenant guards; the state here is small, has no idempotency hazard beyond the setup intent's operation key, and does not belong tangled into it. What it SHARES is the doctrine: every org-keyed slice belongs to one organization, nothing is issued for an organization the gateway is no longer acting as, and a late response for a slice that has moved on is dropped.

The config is the exception to org keying: `GET /v1/billing/config` is deployment-wide, so it survives a tenant switch and is read once.

### `actingAs`

actingAs mirrors billing-store's rule: the organization store's ACTIVE id is the tenant, and a switch in flight means "nobody" — the server has already moved while every in-memory store still names the old organization.

### `LastCardWithAutoTopup`

LastCardWithAutoTopup: the store refuses the DELETE before issuing it.

The backend enforces the same rule with a 409, and the store still honours that answer when it arrives — this is the early, local copy of the check so a customer is told before a round trip, with the same words either way. It is shaped like the refusal (a `status`) so one presenter explains both.

### `openSetups`

The setup intent this browser has open per organization. A retried "Add a card" replays it — same operation key, same intent — rather than leaving two open at the provider. Cleared once the card appears in the list or the dialog is abandoned.

### `CARD_POLL_ATTEMPTS`

How the cards list is polled after a setup confirms. The provider tells the billing service about the new card by webhook, so the row appears a moment after the browser's confirm resolves — not at the same instant.

### `BillingAccountState.cardBusyId`

The card a write is in flight for, so its row can show a spinner.

### `BillingAccountState.cardActionError`

The failure of the last card write, kept whole.

### `BillingAccountState.cardActionKind`

cardActionKind says WHICH action cardActionError belongs to, so the screen explains a failed "make default" as that and not as a failed removal.

### `BillingAccountState.autoTopupSaveError`

The failure of the last PUT, kept whole (a 422 carries the reason).

### `BillingAccountState.autoTopupSeq`

autoTopupSeq is bumped by every save; a rule read that started before a save is discarded when it lands, so it cannot revert the saved rule.

### `BillingAccountState.beginSetup`

beginSetup creates — or REPLAYS — the setup intent for "Add a card". The operation key is minted once per open dialog and reused across retries.

### `BillingAccountState.awaitCard`

awaitCard polls the list until the card the adapter named appears, then closes the open setup. Resolves null if it did not appear in time — which is "not yet", not "failed": the card may still land.

### `BillingAccountState.abandonSetup`

abandonSetup forgets the open setup so the NEXT "Add a card" is new.

### `BillingAccountState.removeCard`

removeCard refuses locally when it would strand an enabled auto top-up.

### `adopt`

adopt makes `orgId` the slice's organization, wiping everything held for a previous one. Returns false — and issues nothing — when the gateway is not acting as that organization.

### `live`

live reports whether a response still belongs to the current slice.

### `fetchConfig`

- `set({ configLoaded: true, configLoading: false, configError: err });`: KEPT WHOLE, and the previous config (if any) kept too: a failed re-read does not make the last answer untrue.

### `loadCards`

- `set({ cardsLoaded: true, cardsLoading: false, cardsError: err });`: A LIST THAT COULD NOT BE READ IS NOT "NO CARDS". The error is kept so the screen says so instead of inviting the customer to add a card they already have.

### `beginSetup`

- `open.created = created;`: The key stays even if the caller abandons: the intent exists at the provider now, and a retry must replay it rather than open another.

### `awaitCard`

- `const found = cards?.find((c) =>`: By (provider, handle) — a handle is unique only per provider (MP-2).

### `setDefaultCard`

- `await get().loadCards(orgId, true);`: The list is RE-READ rather than patched: which card is default is the service's fact, and the auto top-up rule names it too.

### `removeCard`

- `if (`: REFUSED LOCALLY when it would strand an enabled auto top-up with nothing to charge. The service answers 409 to the same request; this says so before the round trip, in the same words.

### `loadAutoTopup`

- `set({ autoTopupLoading: false });`: A save landed while this read was in flight; its answer is the newer fact and this one is stale. Dropping it is the whole point — see saveAutoTopup.

### `saveAutoTopup`

- `const refused = new Error(`: THROUGH THE SAME DOOR AS EVERY OTHER SAVE FAILURE. This used to throw before autoTopupSaveError was touched, and the card's catch keeps nothing of its own ("kept whole in the store and rendered below") — so the customer's typed figures vanished with no banner and no state to render one from. The store is what renders; the store gets the error.
- `const seq = get().autoTopupSeq + 1;`: A SAVE SUPERSEDES EVERY READ IN FLIGHT. Removing or promoting a card triggers a trailing GET of the rule; if that GET is still in the air when this PUT resolves, its (pre-save) answer would land afterwards and quietly revert the store to the old rule with both requests "succeeding". The sequence number is bumped here and checked by loadAutoTopup on landing.
- `set({ autoTopup: rule, autoTopupLoaded: true, autoTopupError: null });`: THE SERVICE'S ANSWER IS THE RULE, not the update that was sent: it may have normalised the amounts, and it names the card.
- `if (live(orgId, gen)) set({ autoTopupSaveError: err });`: KEPT WHOLE: the 422 for "no default card" carries the reason.

## billing-store.ts

The billing screen's state: the wallet read, the deposits this browser knows about, and the one purchase attempt in flight.

EVERYTHING HERE IS KEYED BY ORGANIZATION, AND BY GENERATION. A user can switch orgs without a page load, and a balance is the most misleading thing a UI can show for the wrong tenant: showing org A's $500 while the user is acting as org B is worse than showing nothing, because it is actionable and wrong.

The org id alone is not enough to decide whether a late response is stale — A → B → A returns the same id while a newer A read is already in flight, so an older one completing afterwards would overwrite the newer answer. Every slice therefore carries a GENERATION that increments on every switch, and a completion must match both.

### `CACHE_TTL_MS`

How long a credits read is reused before it is fetched again. Short, because the balance moves with every settled request — but non-zero, because the screen reads it from several places and a per-mount fetch would hammer the gateway.

### `LOCAL_DEPOSITS_PREFIX`

The account's history, and this browser's note of it

THE SERVER LIST IS THE SOURCE OF TRUTH. `GET /v1/billing/deposits` is scoped to the caller's billing subject and returns every purchase the account made, keyset-paginated, newest first. Before it existed this store kept a localStorage list of deposit ids and read them back one at a time, and the screen had to say so: a history that is per-device is not a history, and a purchase made on a phone, by a colleague, or before a cache clear was simply absent — which is what a customer hunting a missing payment reads as "you never took my money".

THE LOCAL RECORD IS KEPT, DEMOTED TO A FALLBACK, AND NEVER BLENDED IN. The judgement, stated here because the next reader will otherwise assume it is dead weight:

- It is NOT a second history. When the list read succeeds, the list is what is rendered — the whole of it and nothing else. A local id the account's own list does not contain is either on a page nobody has asked for yet or not this account's purchase, and appending it to the authoritative answer would produce a list whose provenance a customer cannot reason about.
- It IS the answer when the list read FAILS. A 503 on the list must not render as "no purchases": that is the exact claim this endpoint was added to stop this screen from making. What this browser recorded itself is still true, still readable one id at a time, and is shown under an explicit label saying it is only what this browser knows.
- It also covers the checkout return, which reads ONE deposit by id off the return URL and must be able to show it before — or without — any list.

What it deliberately does NOT do any more is decide what the history is. It is a cache with a stated provenance, and the UI states it.

### `DEPOSIT_PAGE_SIZE`

How many purchases to ASK for in one page of the account's history.

It is a request and not an assumption: the service clamps it (25 default, 100 ceiling), so a client that counted the rows it got back against this number would decide "was that the whole page" against a limit that may have been capped on the way in. Nothing here does that — whether more history exists is read off `next`, which the service publishes only for a page that came back full. That is why this number can change without becoming a correctness question.

### `intentKey`

intentKey identifies one purchase INTENT, independent of how it was typed.

### `DepositOptions`

DepositOptions is the D2 card-entry half of a purchase request.

NONE OF IT IS PART OF THE INTENT. The intent — and so the operation key — is (organization, amount, currency); how the customer pays for it is not a different purchase. A retry that picks a different saved card replays the same deposit, and the service decides what to do with the new card on a replay. Making the card part of the key would let "try my other card" mint a second payable intent for the same money.

### `DepositOptions.mode`

Which leg the client intends; absent means the deployment's default.

### `DepositOptions.paymentMethodId`

A SAVED card to charge server-side, instead of entering one.

### `DepositOptions.savePaymentMethod`

Ask the service to keep the card entered for later purchases.

### `BillingState.orgId`

The organization every field below belongs to.

### `BillingState.generation`

Increments on every organization change. A response must match BOTH the org and the generation, so an A → B → A round trip cannot let a stale A read overwrite a newer one.

### `BillingState.creditsLoaded`

True once a credits read for this slice has completed.

### `BillingState.creditsFresh`

True only while the held balance came from a read that SUCCEEDED.

`lastError` cannot answer this: it is cleared when the next read starts, so for the duration of a retry the retained figures looked current again and the screen went back to saying "Billing is active" and "Spendable now" about a balance nobody had managed to re-read.

### `BillingState.lastError`

The refusal or failure the last read produced, kept whole.

### `BillingState.rememberedDepositIds`

Deposit ids this browser started for `orgId`, newest first.

### `BillingState.depositOrder`

Deposit ids from the ACCOUNT'S OWN LIST, in the order the service returned them (newest first), across every page loaded so far.

This is the history. `rememberedDepositIds` is not, and the two are kept apart rather than merged so the screen can say which one it is showing.

### `BillingState.depositsCursor`

The keyset cursor for the next page, or null when the loaded pages are the whole history.

Null is a POSITIVE statement — the service publishes `next` only when a page came back full, so its absence means "that was the end" rather than "ask again to find out". The converse does NOT hold: a full LAST page carries a cursor too, so following one can legitimately return nothing.

### `BillingState.depositsListError`

The failure of the last LIST read, kept whole; null when it succeeded.

It is the difference between "this account has no purchases" and "nobody could ask". Rendering the first from the second is the accuracy failure the list endpoint exists to remove.

### `BillingState.depositsListed`

True once the account list has answered — successfully or not — for this slice.

### `BillingState.depositsPaging`

True while a FURTHER page is being fetched, distinct from the first read.

### `BillingState.depositsPagingError`

The failure of the last "load more", kept SEPARATE from `depositsListError`.

They are different facts and folding them together was a real bug: the screen falls back to this browser's local record when the account's list could not be read, so a page-two failure recorded as a list failure would throw away the pages that HAD loaded and replace the account's history with whatever this browser happened to remember. A page that failed to load says nothing about the pages that did.

### `BillingState.unreadableDepositIds`

Ids whose read failed for a reason that does NOT mean "gone".

### `BillingState.depositsLoaded`

True once the list (or, failing that, every remembered id) has settled.

### `BillingState.pendingPurchase`

The purchase this browser started and has not seen finish, if any.

It survives the navigation to the payment provider, which is the whole point: without it, "cancel, then click again" started a SECOND payable session for the same intent.

### `BillingState.pendingPurchaseUnsaved`

True when the open purchase could NOT be written to local storage.

That record is the only thing standing between one uncertain attempt and two payable sessions across a reload. When it is missing the customer is told, rather than left assuming a protection that is not there.

### `BillingState.unverifiedPurchase`

The BROWSER-WIDE block, if any, independent of the active organization.

It has to be visible whatever tenant is on screen: the reload that follows the switch which caused it usually lands somewhere else, and a customer who can only see "blocked" with no way to acknowledge it is stuck.

### `BillingState.fetchCredits`

fetchCredits reads the wallet. Resolves TRUE only when this call leaves the slice holding a FRESH balance.

The boolean matters because a caller that has just announced a credit needs to know whether the figure beside it is the post-credit one. Swallowing the failure and resolving anyway is how "Credit added" ended up next to a stale balance, described as authoritative.

### `BillingState.loadDeposit`

loadDeposit reads one purchase. `force` bypasses the single-flight entry, which is what an explicit retry needs: joining the promise left behind by a request that hung would make "Try again" do nothing, forever.

### `BillingState.loadDeposits`

loadDeposits reads the ACCOUNT'S purchase history — the first page of it — and falls back to this browser's local record only if that read fails.

The fallback is not a merge. Either the account answered, in which case its answer is the history, or it did not, in which case the screen says so and shows what this browser happens to know.

### `BillingState.loadMoreDeposits`

loadMoreDeposits appends the next keyset page.

It appends rather than replaces because the cursor is exclusive and the pages are disjoint by construction — and because a customer who has scrolled back through six months of purchases must not have them vanish when the seventh page arrives.

### `BillingState.loadRememberedDeposits`

loadRememberedDeposits reads back the ids THIS BROWSER recorded, one at a time.

It is no longer the history. It runs when the account's own list could not be read, and what it produces is labelled as this browser's note rather than presented as the account's purchases.

### `BillingState.adoptDeposit`

adoptDeposit takes a deposit id THIS BROWSER HAS NOT VOUCHED FOR — one read off the checkout return URL — and files it locally only if the scoped read confirms it belongs to this organization.

Resolves with the deposit AS THIS CALL READ IT, or null. Returning the row rather than a flag matters: the caller must render the answer it received, not whatever the history sweep later left in the map for the same id.

An id that 403s, 404s or cannot be read leaves NOTHING behind: writing it first meant a user who switched tenant with the return URL still in the address bar filed another organization's purchase into this one's record, permanently.

### `BillingState.forgetPendingPurchase`

forgetPendingPurchase abandons the open session so the NEXT purchase is a new one. It is an explicit act, never a side effect: forgetting it silently is exactly how the same intent became two payable sessions.

### `BillingState.acknowledgeUnverifiedPurchase`

acknowledgeUnverifiedPurchase releases the BROWSER-WIDE block, and only for the id the customer was actually shown.

It is separate from `forgetPendingPurchase` on purpose: abandoning an ordinary session in one organization must not silently release a block about a purchase that may belong to another.

### `readRememberedIds`

- `return [];`: Quota, privacy mode, or a value some other build wrote. An unreadable local record is an empty one, never an error the customer sees: it is a convenience, and the purchases it points at are unaffected.

### `rememberInStorage`

rememberInStorage records a purchase under ITS OWN org, active or not.

### `outstandingKeys`

The keys of purchase intents that are OUTSTANDING — created, or attempted and left uncertain by a lost response.

A map rather than one slot, because switching to a different amount must not discard the key of an attempt whose outcome nobody knows: retrying THAT intent later has to replay it, not buy a second time. An entry is removed only when its purchase has demonstrably been created.

### `PENDING_PURCHASE_PREFIX`

The purchase that is still open

A checkout session the customer walked away from IS STILL PAYABLE until it expires. The in-memory idempotency map does not survive the navigation to the provider and back, so "cancel, then click again" minted a fresh key and started a SECOND payable session — and a customer who paid the retry and then went back and finished the first one was charged twice.

So the open purchase is written down: its intent, its operation key and the deposit it created. A retry of the same intent replays that key and returns the same session; starting a genuinely different purchase is a deliberate act (`forgetPendingPurchase`), not a side effect of clicking the button again.

### `PendingPurchase.scopeUnverified`

True when a tenant switch overtook the POST and this client cannot say which organization the purchase belongs to.

A record in this state is NOT replayable. Replaying it would re-open a checkout for an organization nobody can name — or, if the backend scopes idempotency per subject, create a second session. Only support (or the customer explicitly abandoning it) resolves it.

### `PendingPurchase.depositId`

The purchase this attempt created, once it is known.

ABSENT MEANS UNCERTAIN, not absent: the POST was issued and its answer was never seen — a timeout, a closed laptop, a reload. The backend may well have created the deposit, so the key is written down BEFORE the request so that a retry after any of those replays it instead of buying again.

### `writePending`

writePending records the open purchase. It reports whether it SUCCEEDED.

Everywhere else in this file a failed write is a shrug — a local record is a convenience. Here it is not: this record is the only thing that stops a reload from turning one uncertain attempt into two payable sessions. When it cannot be written the customer is told, because the protection they would otherwise assume is not there.

- `if (value === null) memoryPending.delete(orgId);`: THE IN-MEMORY COPY IS KEPT EITHER WAY. Storage can refuse (private mode, a full quota), and a guard that consulted only storage would then not see the open purchase at all — the failure mode being guarded against, restored by the guard's own blind spot. It does not survive a reload; that is what the refusal below is for.

### `clearStoredPending`

clearStoredPending removes ONLY the shared copy, leaving memory alone.

### `memoryPending`

The open purchase per organization, for when storage cannot hold it.

### `memoryTombstones`

The operation key this session removed, per organization.

IT NAMES WHAT WAS REMOVED, not merely that something was. A bare "this org is cleared" flag outranked storage forever — so after this tab abandoned a session, a NEWER session persisted by another tab was invisible here and a second payable checkout could be created for it.

### `currentPending`

currentPending is the open purchase from EITHER place it may live.

MEMORY WINS. Both are written on every change, so when they disagree memory is the one that saw the newer write — a storage update that FAILED leaves the older, replayable value behind, and preferring it hands back exactly the record the newer write was trying to replace.

- `const removedThis = memoryTombstones.get(orgId) === stored.opKey;`: A tombstone is knowledge about ONE record — this session removed exactly that operation. A record another tab wrote since is a different one.
- `return stored;`: STORAGE IS THE SHARED TRUTH. Preferring memory blindly let a stale tab ignore a session another tab had opened and overwrite its record.

### `pendingConflict`

pendingConflict reports that memory and storage name DIFFERENT open purchases for this organization.

It happens when this tab holds a record its own write could not persist while another tab has since opened one of its own. Neither may be discarded — this one may have created a deposit, that one certainly did — so the transition is refused rather than resolved by guessing.

### `UNVERIFIED_PURCHASE_KEY`

The purchase nobody can attribute

BROWSER-GLOBAL, not per organization. A tenant switch that overtook a POST means the deposit may belong to EITHER organization — so filing the block under the one that happened to be active let the hard reload land in the other one and start a second payable session for it. The block is on the browser until somebody deals with it.

### `UnverifiedBlock.orgId`

The organization slot the blocked record was written to, and its operation key. Without them, acknowledging from the organization the post-switch reload happened to land in cleared only THAT slot — and returning to the originating one found a `scopeUnverified` record with no control to release it and every purchase refused.

### `readUnverified`

readUnverified answers with the block this BROWSER is under.

STORAGE FIRST. Preferring the tab-local copy permanently meant a tab that had seen `dep_1` kept seeing it after another tab acknowledged that one and recorded `dep_2` — and acknowledging the stale id then deleted the entry protecting the newer one.

### `LockManagerLike`

withPurchaseLock serialises the whole read-decide-persist-POST transition ACROSS TABS of this origin.

Two tabs could otherwise both read no open purchase, mint different keys and create two payable sessions — each one individually correct. The Web Locks API is the browser's own answer to that. Where it is missing the sequence still runs: refusing to sell in an older browser is the worse trade, and the pre-POST record still covers the reload case, which is the common one.

### `TERMINAL_STATUSES`

TERMINAL_STATUSES are the ones after which a purchase can no longer be paid.

`pending` and `paid_pending_credit` are deliberately absent: the first is a session still open at the provider, and the second is money that has arrived and is being applied. Neither authorises starting a second purchase.

### `inFlight`

The request in flight, WITH the intent it belongs to. A second submission joins it only if it is the same intent — otherwise a caller who switched org or amount would be handed somebody else's checkout URL.

### `depositReads`

One read per deposit at a time, keyed by org AND id.

The checkout landing and the history sweep ask for the same deposit at the same moment. Two requests in flight can answer out of order, and the later answer overwriting the earlier one is not the hazard — the EARLIER answer overwriting the later one is: a stale `pending` replacing a fresh `charged_back` makes the screen describe a moment that has passed, in the one direction that reassures. Single-flighting removes the race rather than racing to detect it.

### `REQUEST_TIMEOUT_MS`

How long a joined caller waits on somebody else's request before giving up.

A single-flight map with no expiry turns one request that never settles into a permanent one: the checkout return and every "Try again" join the same dead promise and the screen waits forever. `fetch` has no default timeout, so this is the only thing that ends that wait. It does not cancel the request — it releases the CALLER, which is what the customer is stuck behind.

### `PurchaseAlreadyOpen`

UnverifiedPurchaseScope: the purchase was created, and this client cannot say for WHICH organization.

A tenant switch that began while the POST was in flight can be processed by the gateway first, so the deposit belongs to the organization the server moved to — not the one the customer was looking at. Opening its checkout would take money for a tenant nobody chose, and filing it locally would put it in the wrong record. The id is carried so support can resolve what the client cannot.

- `export class PurchaseAlreadyOpen extends Error {`: PurchaseAlreadyOpen: a different purchase is already open in this browser.

  The open session stays payable until it expires, so starting another one is a decision — "I want two purchases" — and not something a customer should walk into by editing the amount and pressing the same button.

### `PurchaseProtectionUnavailable`

PurchaseProtectionUnavailable: this browser cannot remember the attempt.

The pre-POST record is the only thing that makes a retry after a reload a REPLAY rather than a second purchase. Private browsing, a full quota or a blocked storage API removes it — so the purchase is refused rather than made without a safeguard the customer has no way to know is missing.

### `UnverifiedPurchaseScope`

- `:`: NO ID IS A REAL STATE, not a formatting accident. The answer to the purchase named an organization this app could not reconcile AND was unreadable enough to withhold the id — so there may be a purchase and this browser cannot name it. Saying that plainly, with the time, is the only honest instruction; the alternative was a sentence ending in "quote purchase id  to support".

### `readSequence`

The newest read sequence APPLIED per deposit, and the counter that issues them.

A forced read deliberately starts a second request for a deposit that already has one in flight — which reopens the very race single-flighting closed: if the older request answers last, a stale `pending` overwrites a fresh `charged_back`. Single-flighting alone cannot cover it, because a retry MUST be allowed to bypass a hung request. So ordering is enforced where it actually matters: at the point a response is written.

### `claimApply`

claimApply reports whether this response should overwrite what is held.

SEQUENCE ORDERS ISSUANCE, NOT OBSERVATION. A forced read issued second can still reach the backend first and come back with the older snapshot, so deciding on sequence alone can discard a `charged_back` in favour of a `pending` that the backend produced earlier. The BACKEND'S OWN `updated_at` is what orders the snapshots; the sequence is the tie-break for rows that carry no usable timestamp.

### `timestampOf`

timestampOf returns a COMPARABLE key for a deposit's `updated_at`.

`Date.parse` truncates to whole milliseconds, so two RFC3339 instants inside the same millisecond compare equal and the decision falls back to request order — which is exactly the fallback this function exists to avoid. The fractional digits beyond milliseconds are kept as a second component.

- `const fraction = /\.(\d+)/.exec(raw)?.[1] ?? "";`: Everything after the first three fractional digits, padded to a fixed width so a plain string comparison orders it numerically.

### `compareTimestamps`

compareTimestamps orders two keys from `timestampOf`.

### `readDeposit`

readDeposit is the single-flighted read every caller goes through.

The key carries the GENERATION as well as the org, so a promise started before an organization switch is never reused after one — the response belongs to the scope the request was issued in, and that scope is gone.

`force` starts a NEW request rather than joining: an explicit retry that joins the promise left by a request which hung would do nothing, forever. The caller must gate the write on `claimApply(key, seq)`.

### `depositReadKey`

depositReadKey mirrors readDeposit's key, for the apply-ordering guard.

### `actingAs`

actingAs reports whether the gateway would still act as `orgId` right now.

THE BILLING STORE'S OWN `orgId` CANNOT ANSWER THIS. `switchOrganization` calls `POST .../set-active` and only then reloads the page, so between the response and the navigation the SERVER is already acting as the new organization while every in-memory store still names the old one. A request issued in that window is scoped to the new org and tagged with the old — which is how one tenant's balance gets written into another's slice, or one tenant's 404 deletes another's local record.

`activeOrganizationId` does not change during a switch (the reload is what updates it), so `isSwitching` is the signal that matters.

### `inFlightCredits`

The credits read in flight, so a FORCED refresh can chain onto it instead of being dropped (which left the checkout return showing a pre-credit balance) or racing it (which lets a stale answer land last).

### `depositBatchToken`

A monotonically increasing token per history sweep.

Identity of the id ARRAY is not enough: a mount/effect replay starts two batches over the same array, and the older one then passes an identity check and clears "loading" while the newer batch is still outstanding — hiding the incomplete-list warning behind a table that looks finished.

### `depositListToken`

The same idea for the ACCOUNT'S list, and a SEPARATE counter on purpose.

Sharing `depositBatchToken` was subtly wrong: a list read that fails hands off to the per-id sweep, and that sweep takes a token of its own — so a second, forced list read already in flight would find the counter moved and discard its own successful answer, leaving the screen on the fallback with an error banner over a list that had in fact just been read.

An organization switch does not need to touch this one: every list attempt is already gated on the slice's GENERATION, which a switch changes.

### `depositPageToken`

Ownership of the OUTCOME of a "load more", distinct again from both tokens above.

The flag alone cannot carry it: a page-two request for cursor A can still be in flight when a forced first-page reload installs cursor B and clears the flag, and a page-two for B then sets it again. When A finally settles, "clear the flag and go" clears state that now belongs to B — re-enabling the control while B is still running, which invites a duplicate request. So every "load more" takes a token, a settled first page revokes all of them, and a request that finds its token stale walks away WITHOUT touching anything: the state it would touch is somebody else's.

### `inFlightDepositList`

The list read in flight, so an ORDINARY caller joins it instead of racing it.

A token alone is not single-flighting, and the difference is not academic. The screen's effect can run twice over the same slice — a StrictMode double invoke, a re-render that changes one of its dependencies — and both calls would issue, because `depositsListed` is still false while the first is outstanding. The token then makes the LATER one win, so a first response that succeeded is discarded in favour of a second that may fail, and a transient failure moves the screen to the local-record fallback while a perfectly good list is sitting in a resolved promise nobody read.

A FORCED read still supersedes: the retry button has to be able to bypass a read that hung, which is the same reasoning `loadDeposit` uses for `force`.

### `fetchCredits`

- `if (!actingAs(orgId)) return false;`: NOTHING IS ISSUED FOR AN ORGANIZATION THE GATEWAY IS NO LONGER ACTING AS.
- `depositReads.clear();`: A DIFFERENT TENANT. Everything held is about somebody else, so it goes — including the error, which would otherwise explain a refusal the new org never received, and the in-flight reads, whose responses belong to a scope that no longer exists.
- `if (!force) return false;`: A FORCED READ IS NOT A DUPLICATE OF THE ONE ALREADY RUNNING. Dropping it here is how the checkout return showed "Credit added" beside the balance as it was BEFORE the credit: the mount's ordinary read had already started, the forced one was swallowed, and nothing re-read afterwards.

  It CHAINS onto the current read rather than racing it. Two concurrent reads can answer out of order, and the stale one landing last is the very failure this is meant to prevent.
- `if (inFlightCredits) await withTimeout(inFlightCredits).catch(() => {});`: BOUNDED. A read that never settles would otherwise make every forced refresh behind it wait forever.
- `return state.credits !== null && state.lastError == null;`: Served from the cache. It is fresh by this store's own definition, and only if the last read actually produced a balance.
- `if (!current(get(), orgId, gen)) return false;`: THE SLICE MAY HAVE MOVED ON WHILE THIS WAS IN FLIGHT. Applying it now would paint one org's balance onto another's screen, or an older read over a newer one after an A → B → A round trip — or, if the tenant switch is mid-flight, one org's balance read under another's scope.

  THE LOADING FLAG IS STILL CLEARED for an unchanged slice. Leaving it set stranded the screen on a spinner when a switch FAILED: nothing re-triggered the effects and nothing was in flight to finish.
- `set({`: THE ERROR IS KEPT WHOLE, not flattened to a message. A billing refusal carries the code and the top-up pointer that make it actionable, and a store that stored only `err.message` would throw both away before the component that needs them ever saw them.

  The previously-read credits are KEPT too: a failed refresh does not make the last known balance untrue, and blanking the card would replace a slightly stale figure with no figure at all.
- `creditsFresh: false,`: The figures held are now OLD. `lastError` is cleared when the next read starts; this is not, so a retry in flight cannot make a stale balance look current again.

### `startDeposit`

- `if (!actingAs(orgId)) {`: A PURCHASE IS THE ONE CALL THAT MUST NEVER LAND IN THE WRONG TENANT'S WALLET. If the gateway is no longer acting as this organization — or is mid-switch, where the server has already moved and every in-memory store still says otherwise — nothing is sent.
- `if (inFlight && inFlight.intent === key) return inFlight.promise;`: SINGLE-FLIGHT THE SAME INTENT ONLY. A double click, two mounted forms or a StrictMode double-invoke join one request; a caller who switched org or amount does NOT, because handing them somebody else's checkout URL would send them to another organization's payment page.
- `const owns = () => get().orgId === orgId;`: THE FLAG IS SET AND CLEARED UNDER THE SAME CONDITION. Setting it unconditionally while clearing it only for a matching slice left the form spinning forever whenever the two disagreed.
- `const promise = withPurchaseLock(async () => {`: EVERYTHING FROM HERE IS ONE TRANSITION, ACROSS TABS. Two tabs could otherwise both read no open purchase, mint different keys and create two payable sessions — each one individually correct.
- `inFlight = null;`: EVERY EXIT CLEARS THE SLOT, including the refusals raised before the request is issued. Leaving it set made the next attempt fail with "another purchase is already being started" — forever.

### `runPurchase`

- `if (!actingAs(orgId)) {`: RECHECKED INSIDE THE LOCK. The check before acquiring it can be arbitrarily stale — another tab may have held the lock while the organization switched underneath — and the POST would then fund the organization the server had moved to.
- `const unverified = readUnverified();`: A PURCHASE NOBODY CAN ATTRIBUTE BLOCKS THE WHOLE BROWSER. The tenant switch that caused it means the deposit may belong to either organization, so a block filed under one of them let the reload land in the other and buy again.
- `const conflict = pendingConflict(orgId);`: ONE KEY PER INTENT, REUSED ACROSS RETRIES, and the intent is the CANONICAL amount — `25` and `25.00` are the same purchase, and treating them as different is how a retry through the preset button becomes a second charge.

  THE OPEN SESSION OUTRANKS THE IN-MEMORY MAP, because it survives the navigation to the payment provider and back. A customer who cancelled and clicked again used to mint a fresh key here — a second payable session for the same intent, and a double charge if they later went back and finished the first one. TWO DIFFERENT OPEN PURCHASES, one in memory and one in storage. This tab's write failed to persist while another tab opened its own; neither may be discarded, so nothing new starts until somebody resolves it.
- `if (open?.scopeUnverified) {`: A DIFFERENT INTENT WHILE ONE IS OPEN IS REFUSED. Replaying only on an exact intent match meant editing the amount and pressing the same button opened a SECOND payable session — walking straight past the "start a separate purchase" decision the customer was supposed to make. INDEPENDENTLY OF THE GLOBAL MARKER. If that marker was lost — a storage failure, another tab's cleanup — the record itself still says this purchase cannot be attributed, and replaying it would open a checkout for an organization nobody can name.
- `persisted = writePending(orgId, {`: WRITTEN DOWN BEFORE THE REQUEST, without a deposit id: from here on the attempt is UNCERTAIN, and a timeout, a closed laptop or a reload must not lose the key. Recovering it is what turns the next attempt into a replay instead of a second purchase.
- `if (!persisted) {`: WITHOUT THAT RECORD THERE IS NO PROTECTION ACROSS A RELOAD, and the customer would find out only by being charged twice. Nothing is sent: refusing to sell in a browser that cannot remember the attempt is a worse experience and a much better outcome.
- `const operationKey = opKey;`: The key is re-bound as a const because the block below reads it from a closure, and TypeScript's narrowing of a captured `let` does not follow it in there — the value is settled by this point either way.
- `const blockUnattributable = (depositId: string): never => {`: BLOCKED FOR THE WHOLE BROWSER, with the id. The deposit may belong to either organization, so a block filed under one of them let the reload land in the other and buy again.

  Factored out because there are now TWO ways to arrive here: the switch this client noticed itself, and the gateway telling us outright that it scoped the purchase to somebody else.
- `writePending(orgId, null);`: The block could not be written down. A REPLAYABLE record left in storage would then survive the reload while the block did not — the worst combination — so the record is removed instead. The purchase is not lost: its id is on the error the caller renders.
- `let attributed = false;`: BOUNDED, like every other call. A POST that never settles left `inFlight` and `isDepositing` set forever: the same intent retried joined a dead promise and every other purchase was refused. The operation key survives the timeout, so the retry replays.

  `attributed` is the gateway's own answer to "whose purchase is this", read off the response rather than inferred from state this client does not own. It stays FALSE when the header is absent, which is what an older gateway sends — so nothing below changes behaviour for those deployments.
- `mode: options?.mode,`: The card-entry half rides along WITHOUT touching the key: the intent is the money, not the card. `undefined` fields are dropped by JSON.stringify, so a checkout-mode request is byte-for-byte what it was before D2.
- `if (err instanceof BillingScopeError) {`: THIS CLIENT CANNOT SAY WHOSE PURCHASE THAT WAS — either because the gateway named another tenant, or because it named one in a form this app could not read. Both are `BillingScopeError`, and both mean the same thing here: a POST went out and nothing on the way back established that its effect belongs to `orgId`.

  WHETHER A PURCHASE EXISTS IS A SEPARATE QUESTION, and it is decided by the STATUS, never by the presence of an id. The scope check runs on every response, refusals included, so the error alone proves nothing — and the tempting shortcut, "block only when the body named a deposit", is wrong in the most expensive direction: a 2xx whose body was truncated or unparseable created a purchase for a tenant nobody here can name AND withheld its id, which is precisely the case that must not pass silently.
- `if (!definitivelyNotCreated(err)) {`: THE STATUS DECIDES, NEVER THE PRESENCE OF AN ID. A definitive refusal (400/401/403/404/422) declined the request outright under whichever tenant processed it, so no purchase exists anywhere — including when the refusal body happens to name a deposit id, which on a refusal is a reference, not a creation. Blocking on the id's presence would wedge the whole browser over a purchase that provably was not made.

  Everything else — a 2xx, a 5xx, an unreadable body — leaves the question open, and an open question about a purchase in another tenant is exactly what the browser-wide block is for. It is filed with the id when the body carried one and WITHOUT one when it did not: a block naming no purchase is poor to read, and a purchase nobody knows to chase is worse.
- `}`: A definitive refusal falls through to the ordinary catch below, which clears the operation key — rightly: nothing was created anywhere, and holding the key would only block correcting the amount. Everything else was blocked above, and the block is what stops a second purchase.
- `if (!attributed && !actingAs(orgId)) {`: WHICH ORGANIZATION WAS THIS CREATED FOR? If a tenant switch started while the POST was in flight, the gateway may have processed `set-active` first — so the purchase belongs to an organization this client cannot name. It is not filed anywhere and not opened; the caller is told, with the id, so support can resolve it.

  UNLESS THE ANSWER NAMED THE TENANT ITSELF. `attributed` means the gateway asserted, on this very response, that it scoped the purchase to `orgId` — which is a fact about the deposit, where `actingAs` is only this client's belief about a server-side value that may have moved since. When the response settles the question there is nothing left to be unsure about, so no block is filed: that machinery exists precisely because nothing could confirm a purchase's tenant after the fact, and now something can.
- `outstandingKeys.delete(key);`: The purchase exists. The intent is no longer UNCERTAIN — but it is not finished either: the session is payable until the provider says otherwise, so it is written down rather than forgotten.
- `const ids = rememberInStorage(orgId, created.deposit_id);`: REMEMBERED UNDER ITS OWN ORG, active or not. A user who switched tabs mid-checkout must not lose the record of a purchase they made.
- `return created;`: The deposit itself is NOT stored here. What `createDeposit` answers is the checkout session, and the purchase has not happened yet — storing it as a deposit row would show the customer a purchase before they have paid for one.
- `if (`: A DEFINITIVE REFUSAL PROVES NOTHING WAS CREATED, so holding the key is wrong twice over: it tells the customer their purchase "may exist", and it blocks them from correcting the amount and trying again. Only an AMBIGUOUS failure — a timeout, a dropped connection, a 5xx — leaves the question open, and that is what the retained key is for.

### `loadDeposit`

- `const readKey = depositReadKey(orgId, gen, depositId);`: ONE READ PER DEPOSIT AT A TIME. The checkout landing and the history sweep both ask for the same id, and two answers can arrive out of order — the stale `pending` overwriting the fresh `charged_back` is the direction that reassures wrongly.
- `if (!claimApply(readKey, seq, deposit, get().deposits[deposit.deposit_id])) {`: A FORCED RETRY RUNS ALONGSIDE THE READ IT BYPASSED, so the two can answer out of order. Only the newest answer is written — otherwise a stale `pending` replaces a fresh `charged_back`.
- `await settleTerminal(orgId, deposit, set, () => get().orgId === orgId);`: The session record is closed OUTSIDE the reducer, under the purchase lock: read-then-clear as two separate steps let another tab replace the record in between.
- `const ids = get().rememberedDepositIds.filter((id) => id !== depositId);`: A deposit this browser remembers but the backend does not have is a stale local entry — the ONLY failure that authorises forgetting it. It leaves the account's own list too: a row the service listed and then answered 404 for is one it no longer has, and keeping a placeholder in the order would render an empty line forever.
- `set((state) => ({`: A 403 or a 503 says nothing about whether the purchase exists. It is KEPT and RECORDED as unreadable, so the history can say it is incomplete instead of quietly presenting itself as the whole truth.

### `adoptDeposit`

- `return null;`: NOTHING IS WRITTEN. An id off the address bar that this organization cannot read is not this organization's purchase — or not readable right now — and either way filing it here would put another tenant's purchase into this one's local record, permanently.
- `const held = get().deposits[deposit.deposit_id];`: WHEN A NEWER SNAPSHOT IS ALREADY HELD, THAT is what the caller gets. The landing banner must render the accepted answer, not the one this call happened to receive — returning the rejected older row would put the superseded outcome on screen beside the newer one in the list.

### `loadDeposits`

- `if (get().orgId === orgId) set({ depositsLoading: false });`: Not this organization's moment — but the flag is still cleared, so a switch that FAILS leaves a screen that can retry rather than a spinner nothing will ever finish.
- `const held = get();`: ONE LIST READ PER SLICE unless asked again. The screen's effect re-runs on several dependencies; re-listing on each would put a request on the gateway for every render that touched the organization id.

  A slice whose last list read FAILED is not "already loaded": the retry button has to be able to try again without `force`.
- `` const flightKey = `${orgId}|${gen}`; ``: AN ORDINARY CALLER JOINS THE READ IN FLIGHT rather than starting a second. `depositsListed` is still false while the first is outstanding, so the check above does not catch a duplicate — and two reads that both issue let the token discard whichever answered first, which is how a successful list gets replaced by a transient failure and the screen drops to its fallback.

### `runList`

- `const seq = ++readSequence;`: The sequence is taken at ISSUE time and applied to every row on the page, so a page that overtakes a single-deposit read is ordered against it by the same rule everything else here uses — the backend's own `updated_at` first, issue order only as the tie-break.
- `depositPageToken++;`: A SETTLED FIRST PAGE REVOKES EVERY OUTSTANDING "LOAD MORE". Whatever page-two request is still in flight is answering a list this replaces, and it must neither splice its rows in nor touch the flags a future page request will own.
- `await settleListedTerminals(orgId, page, set, get);`: A terminal purchase in the account's own list closes the open session record, exactly as a single read does. Without it a customer who paid on another device came back to a browser still guarding a session the provider had already settled.
- `depositPageToken++;`: A LIST THAT COULD NOT BE READ IS NOT AN EMPTY HISTORY, and the error is kept WHOLE so the screen can render the refusal's own code rather than "no purchases". This is the single most important distinction on this screen: the endpoint exists so a customer can rule out "you never took my money", and answering that question with silence would be worse than not having it.

  The revocation happens on THIS path too: the cursor is being nulled, so an in-flight "load more" is answering a list that no longer exists, and its flag is cleared here rather than left for it to settle.
- `depositsPagingError: null,`: A fresh attempt at the whole list supersedes whatever the last "load more" did or did not manage.
- `await get().loadRememberedDeposits(orgId, options);`: THE LOCAL RECORD IS THE FALLBACK, NOT A SUPPLEMENT. It runs only on the failure path, and the screen labels what it produces as this browser's own note rather than the account's history — see the doctrine at the top of this file.

### `loadMoreDeposits`

- `if (!cursor || state.depositsPaging || state.depositsLoading) return;`: NO CURSOR MEANS THE END, not "try and see". The service publishes `next` only for a page that came back full, so its absence is an answer.
- `const pageToken = ++depositPageToken;`: OWNERSHIP IS TAKEN UP FRONT, and every settle path below checks it first. "Is my cursor still the one held" is not enough: a request that finds its cursor stale still used to clear the paging flag on the way out, and that flag may by then belong to a NEWER page request started after a reload — clearing it re-enables the control mid-request and invites a duplicate. A stale token walks away touching NOTHING.
- `if (pageToken !== depositPageToken) return;`: A settled first page revokes every outstanding page token, so a page answering a replaced list — the "page 2 of the old list under page 1 of the new one" splice — is stale here whether it succeeded or not.
- `if (pageToken !== depositPageToken) return;`: The failure of a superseded request is about a page nobody asked for: writing it would put "earlier purchases could not be loaded" over a history that has since been reloaded successfully, and touching the flag would release a control a newer request is holding.
- `set({ depositsPaging: false, depositsPagingError: err });`: THE PAGES ALREADY LOADED STAY, AND SO DOES THE FACT THAT THEY CAME FROM THE ACCOUNT. They were read successfully and are still true; only the attempt to reach further back failed. Recording this as a LIST failure would send the screen to its local-record fallback and replace the account's history with whatever this browser remembered — losing the pages the customer was already looking at. The cursor is KEPT so the control can be pressed again.

### `loadRememberedDeposits`

- `if (get().orgId === orgId) set({ depositsLoading: false });`: Not this organization's moment — but the flag is still cleared, so a switch that FAILS leaves a screen that can retry rather than a spinner nothing will ever finish.
- `const token = ++depositBatchToken;`: A MONOTONIC TOKEN, not the identity of the id array. Two batches started over the SAME array both pass an identity check, and the older one then clears "loading" while the newer is still outstanding.
- `set((state) => ({`: THE STALE MARKS SURVIVE THE RETRY, and each one is cleared only by its own successful read. Wiping them all at the start turned every known-unreadable row green again for the duration of the request — the reassuring answer, shown precisely while nobody could confirm it.
- `for (const id of ids) {`: Sequential rather than parallel: this is a support-grade list bounded at MAX_REMEMBERED_DEPOSITS, and firing twenty-five requests at the gateway to render a table nobody is waiting on is not a trade worth making.
- `await get().loadDeposit(orgId, id, options?.force);`: AN EXPLICIT RETRY STARTS A NEW REQUEST. Joining the entry left by a read that hung is how a "Try again" button does nothing forever.
- `if (!current(get(), orgId, gen) || token !== depositBatchToken) return;`: ONLY THE NEWEST BATCH MAY SETTLE THE FLAGS.

### `forgetPendingPurchase`

- `await withPurchaseLock(async () => {`: UNDER THE SAME LOCK as a purchase. Abandoning outside it let this tab decide "nothing is open" while another tab was midway through writing a session that very much was.
- `const stored = readPending(orgId);`: THE RECORD THE CUSTOMER WAS SHOWN, named by the caller. Re-deriving it here read whatever was current when the lock was finally acquired, which can be a session another tab opened in between — so the click discarded a purchase nobody had looked at and left the displayed one untouched.
- `outstandingKeys.delete(target.intent);`: The intent's key goes too — otherwise "start a separate purchase" would replay the very session it was meant to leave behind.
- `memoryTombstones.set(orgId, opKey);`: The tombstone NAMES the record it removed, so a session another tab writes afterwards is still seen.
- `set({`: Whatever remains — an uncertain attempt this tab still holds — keeps guarding. It was never the record being abandoned.

### `acknowledgeUnverifiedPurchase`

- `await withPurchaseLock(async () => {`: A DEDICATED ACKNOWLEDGEMENT, tied to the id the customer was shown. Folding it into "start a separate purchase" meant abandoning an ordinary session in one organization silently released a block about a purchase in a possibly different one — which the customer never saw.
- `const stored = storedUnverified();`: RE-READ UNDER THE LOCK. Another tab may have acknowledged the id this one was showing and recorded a NEWER block since; removing the entry on the strength of the stale id would delete the protection for the newer one.
- `if (!stored && memoryUnverified?.depositId === depositId) {`: The id shown here is no longer the browser's block. Only this tab's stale copy is dropped.
- `const sourceOrg = blocked.orgId ?? get().orgId;`: THE RECORD FIRST, THEN THE BLOCK. Releasing the block and then failing to remove its record left an operation key whose organization was never established sitting in storage, replayable — the flag that would have stopped it is exactly the write that may have failed, so it cannot be the thing the removal is conditioned on.
- `if (!recordCleared) return;`: THE BLOCK STAYS unless its record is genuinely gone. Releasing it over a record still sitting in storage would hand back a replayable key for a purchase nobody can attribute.

### `reset`

- `unverifiedPurchase: readUnverified(),`: THE BROWSER-WIDE BLOCK SURVIVES A RESET, because it survives a reload: it lives in storage, and nulling it here would model the one situation it exists to prevent — a fresh page that has forgotten it.

### `applyDepositPage`

applyDepositPage writes one page of the ACCOUNT'S history into the slice.

TWO THINGS IT DOES NOT DO, both deliberate:

It does not blindly overwrite a held row. A page read is one more snapshot among several — the checkout landing reads the same deposit by id at the same moment — and a page issued first can answer last with the older state. Every row goes through `claimApply`, so ordering is the backend's `updated_at` and only then issue order, which is the same rule the single reads follow. Without it a fresh `charged_back` from the landing could be replaced by a `pending` the list had produced earlier: the direction that reassures wrongly.

It does not merge the local record in. `depositOrder` is exactly what the service listed, in the service's order — see the doctrine at the top of this file.

- `depositsCursor: page?.next ?? null,`: The cursor is the SERVICE'S, and its absence is the end of the history rather than an unknown — it publishes one only for a page that came back full.
- `unreadableDepositIds: state.unreadableDepositIds.filter((id) => !seen.has(id)),`: An id the account's own list just answered for is READABLE, whatever an earlier per-id sweep concluded. Marks for ids this page did not contain survive: the checkout landing needs its own, and clearing them wholesale would turn a row nobody could re-read green again.

### `settleListedTerminals`

settleListedTerminals closes the open-session record when the account's list shows that purchase is finished.

The list is a legitimate way to learn a purchase is terminal — a customer who paid on their phone comes back to a browser still guarding a session the provider settled hours ago, and nothing else here would ever re-read it. Only the row that IS the open session is considered; the rest of the page says nothing about it.

### `settleTerminal`

settleTerminal closes the open-session record once its purchase is TERMINAL.

UNDER THE LOCK, AND KEYED. Reading the shared record and clearing it as two separate steps let another tab replace it in between — so a stale tab settling `dep_1` erased the guard for an open `dep_2` and the next submission was a third payable session. Only the backend's own status may close a session, and only the record that is still THAT session is removed.

### `definitivelyNotCreated`

definitivelyNotCreated reports whether a failure PROVES no purchase exists.

A 400/401/403/404/422 is the backend refusing the request outright. A timeout, a dropped connection, a 5xx or a 429 is not an answer at all — the deposit may well have been created and the response lost, which is exactly what the retained operation key is for. A 409 is deliberately absent: an idempotency conflict means something with that key already exists.

### `depositIdOf`

depositIdOf digs a deposit id out of a response body of unknown shape.

It is used on the ONE path where the body arrived with an error attached — a purchase the gateway says it scoped to another tenant — so nothing about its shape can be assumed. An id that is not there is not invented: the caller reports the mismatch on its own rather than filing a block naming nothing.

### `current`

current reports whether a response still belongs to the live slice.

## guardrail-store.ts

The active organization's guardrail state: the policies overview, the editor catalog, the key bindings and the settings. Every slice belongs to ONE organization (`orgId`); scoping to another one empties the store and bumps `generation`, so a response that lands after a switch is dropped instead of being shown under the wrong account. Writes are refused while the organization store is switching or names another organization, because the gateway acts for the organization store's active id.

The matches feed and the sandbox are paged / one-shot reads and stay in their components (keyed on the organization id); this store holds what several tabs share.

### `actingAs`

The gateway acts for the organization store's active id; a switch in flight means nobody.

### `GuardrailState.scope`

Points the store at an organization; another one than before empties it.

### `useGuardrailStore`

- `const current = (orgId: number, gen: number) => get().orgId === orgId && get().generation === gen && acting...`: Still the same organization and the same generation as when the read started.
- `const patchPolicy = (p: GuardrailPolicy) =>`: Patches a saved policy into the overview without refetching the counters.

### `write`

Runs a write for the organization, refusing it when the gateway acts for another one.

## home-preferences-store.ts

### `HomePreferencesState`

What the person chose to hide on Home, per device: the setup checklist (for good, per organization) and a warning notice (for a day; a critical notice is never dismissable). Like the theme and the detail mode this is a convenience, not server state — a new browser shows the cards again.

### `HomePreferencesState.setupDismissed`

Organization ids whose setup checklist the person dismissed.

### `HomePreferencesState.noticesSnoozed`

Notice key → ISO time it was dismissed; expires after NOTICE_SNOOZE_MS.

### `noticeSnoozed`

A snoozed warning comes back after a day; the record itself is never deleted.

## org-features-store.ts

### `OrgFeatures`

The active organization's resolved feature map (GET /v1/me/org-features): every known key filled in, so a missing key never has to be guessed at in the UI. Read on demand, cached per organization id, refreshed when the caller asks; a platform administrator flipping a switch shows up on the next load of a gated page rather than requiring a sign-out.

### `OrgFeaturesState.prefetchActive`

prefetchActive reads the features of the caller's SERVER-SIDE active organization before the organization list has answered, and files the answer under the organization id the response names (never a guess). A keyed `load` issued while it is in flight waits for it, so the common case costs one request that started a round trip earlier.

### `useOrgFeaturesStore`

- `if (!orgId) return;`: The endpoint answers for the caller's server-side active organization. Until the client knows which one that is there is nothing to key the answer by, and asking early only duplicates the request made once the organization list resolves.
- `if (!force && pendingActive) await pendingActive;`: The boot prefetch usually answers for this very organization.
- `if (started !== generation || !res.organization_id) return null;`: No active organization yet (a brand-new account): nothing to key by.
- `return null;`: Not recorded: the keyed load that follows reads (and reports) it.

### `useOrgFeatures`

Resolved features of the active organization; `undefined` while unknown.

### `orgFeatureOn`

True only when the organization has the feature resolved ON; unknown reads as off.

### `ORG_FEATURE_INSIGHTS_PROMPT_SUMMARIES`

Prompt text is captured and summarised for this organization (off by default).

### `ORG_FEATURE_BYOK`

Bring your own key: the organization may route inference through its own provider keys (off by default).

### `ORG_FEATURE_DATA_CAPTURE`

Requests and responses are recorded for search and training (off by default; platform console).

### `ORG_FEATURE_GUARDRAILS`

Content policies that flag, mask, cloak or block PII and secrets (off by default; platform console).

## organization-admin-reset.ts

Drops every cache that belongs to the signed-in person.

Signing in, signing out, impersonation and a session taken over from another tab change who the caller IS without a page load. A store left alone would show the next person the previous one's organizations, permissions, balance, cards or policies.

It lives in its own module because the auth store cannot import the organization store directly — the organization service reads the access token from the auth store, so the dependency would be circular.

### `resetIdentityScopedStores`

- `forgetBootstrap();`: The remembered post-login bootstrap belongs to the previous identity.

## organization-store.ts

### `PENDING_MEMBERSHIP_RETRY_DELAYS_MS`

A freshly-created org's membership is mirrored to auth asynchronously via an outbox dispatcher that ticks every ~5s (services/core/internal/infra /jobs/auth_sync_dispatcher_job.go) — switching into it immediately can 403 with "not a member of organization" before that mirror lands. Callers that just created the org can opt into retrying with backoff via switchOrganization's `retryOnPendingMembership` option; ordinary switches (e.g. the sidebar dropdown) default to no retry, since a 403 there usually means the caller genuinely isn't a member (stale org list, removed access) and retrying for 14s would only delay a correct error.

### `OrganizationState.organizationsLoaded`

True once fetchOrganizations has completed successfully at least once. Distinguishes "confirmed zero organizations" from "haven't loaded yet" — callers gating navigation on organizations.length === 0 (e.g. redirecting to the create-organization onboarding page) must wait for this to avoid firing on the initial empty state before the fetch resolves.

### `OrganizationState.adoptOrganizations`

adoptOrganizations takes a GET /v1/me/organizations answer the caller already holds (the post-login bootstrap's last read) exactly as fetchOrganizations would have stored it.

### `resolveActiveOrganization`

resolveActiveOrganization answers "which org am I acting in" from a loaded store. The `active` flag alone is not enough: GET /v1/me/organizations reports active=false on EVERY row for a user who has never set one — the impersonated-owner case, among others — so callers that only read the flag silently see no organization and fall back to read-only. The store's own fallback (first membership) is the same one the gateway applies, so this keeps the UI and the backend agreeing on the target org.

### `loadedState`

- `const activeOrganizationId =`: The gateway is expected to always flag one org as active, but fall back to the first org in the list if none is flagged (e.g. a stale membership state) rather than leaving activeOrganizationId null, which would silently break every org-scoped fetch downstream.

### `switchOrganization`

- `if (attempt < retryDelays.length) {`: Wait before every attempt covered by retryDelays, including the first — a fresh org's membership mirror is almost never ready immediately, so an undelayed first attempt just wastes a round trip on a guaranteed 403.
- `const returnTo = options.returnTo;`: The active org scopes every downstream surface (models, usage, members, ...), so hard-reload and let all data refetch under the new active org. The gateway reads active_organization_id live, so no token refresh is required — a reload is enough.

## organization-welcome-store.ts

### `OrganizationWelcomeState.pendingFor`

The person still to be asked which organization to open.

### `OrganizationWelcomeState.ask`

Asks on a person's first sign-in on this device; later the remembered organization opens directly.

### `OrganizationWelcomeState.askAgain`

Asks again, after the choice could not be carried out.

## platform-rbac-store.ts

### `PlatformPermissions`

- `OrgModels: "org.models.manage",`: Org-scoped management permissions. An organization's own admins hold these for their org; the admin surfaces accept either the platform admin.\* permission or the matching org.\* permission.
- `OrgProvidersManage: "org.providers.manage",`: Bring your own key (owner and admin): the organization's provider keys, their model mappings, routing and templates. Internal prices stay on org.models.manage.
- `OrgAgentsManage: "org.agents.manage",`: Agents on service accounts: create and manage the organization's agents and their keys. Owner and Admin; a team's owners and admins manage that team's agents (team.admin). The Agents page follows the server's per-agent can_manage rather than this flag.
- `OrgBillingView: "org.billing.view",`: Billing (seeded to org owner and admin). The wallet read is gated on view; every purchase is a `manage` write.

### `PlatformRbacState.scopedPermissions`

scopedPermissions keeps the snapshot's buckets INTACT, keyed as the RBAC engine keys them ("platform:", "org:5"). The flattened `permissions` set above is right for nav visibility, where the backend re-authorizes every call — and wrong for a control that claims a capability in a SPECIFIC organization, because a grant held in org A would light the button up in org B.

### `PlatformRbacState.revalidate`

Reads the permissions again behind an open page, which keeps them when that fails.

### `ROLE_RANK`

Role names the RBAC engine assigns at platform/org scope, ranked so the strongest one the caller holds wins. "owner" collapses onto "admin": the app only distinguishes admin and member.

### `permissionsFromSnapshot`

Flatten every granted permission across all scope buckets into one set. The admin section nav gates on permission names only (never on the scope they were granted at), and the backend re-authorizes each call per scope.

### `scopedFromSnapshot`

Keep the buckets as the engine sent them, for the checks that must not flatten. Bucket keys are "\<kind>:\<id>" — "platform:", "org:5".

### `loadPlatformAccess`

- `lastCheckedAt: null,`: Not an answer, so the next caller asks again.

### `revalidate`

- `await pendingAccess;`: A read already on its way may have started before the change.
- `if (generation === accessGeneration) set({ lastCheckedAt: null });`: The page keeps what it knew. The next route check reads again.

### `useOrgPermission`

useOrgPermission checks a permission IN ONE ORGANIZATION, and fails closed.

The store's `permissions` set is flattened across every scope, which is unsuitable for organization navigation or controls: a grant held in org A would enable the purchase button in org B, where the gateway then refuses the write.

It answers false until the snapshot has loaded, which is the conservative direction for a WRITE control: a button that appears a moment late is a much smaller problem than one that promises something the backend will refuse.

Platform standing never grants tenant-internal authority. Only the named organization bucket can satisfy this check.

### `orgPermissionOf`

orgPermissionOf is the rule `useOrgPermission` applies, as a plain function.

It is exported so a test exercises THE SHIPPED SELECTOR rather than a copy of it. A test that reimplements the rule passes just as happily against a regression to the flattened set — it is testing itself.

## ui-preferences-store.ts

### `DetailMode`

Simple / Advanced is an INFORMATION-DEPTH preference, not a permission and not a layout switch. Simple is the default summary; Advanced adds metrics, comparisons and investigation detail on Home, Analytics, People and Agents, and screen width alone decides the arrangement (an adjacent detail panel on a wide display, stacked on a laptop). It is stored per device, like the theme, and is never switched on because a monitor is wide.

### `useAdvanced`

Convenience selector: true when the Advanced depth is selected.

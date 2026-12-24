# tokevo-web/src/stores: tests

## auth-store.test.ts

### `openTab`

One browser tab: its own module instances over the shared localStorage.

## billing-account-store.test.ts

### `getConfig`

Mock the SERVICE, not fetch — the store's job is org scoping, the setup intent's operation key, and the local last-card rule.

### `config`

- `expect(useBillingAccountStore.getState().config?.card_entry).toBe("elements");`: The org-keyed slice moved; the config did not.

### `cards`

- `const explained = explainCardRemoval(useBillingAccountStore.getState().cardActionError, true);`: The same presenter that explains the backend's 409 explains this.
- `expect(await useBillingAccountStore.getState().beginSetup(ORG_A)).toBe(created);`: Once created, asking again returns the SAME intent without a request.

### `auto top-up`

- `expect(s.autoTopup?.enabled).toBe(false);`: The rule held is unchanged: nothing was enabled.
- `const err = useBillingAccountStore.getState().autoTopupSaveError;`: AND SAYS SO WHERE THE SCREEN LOOKS. The card's catch keeps nothing of its own, so a refusal that bypassed autoTopupSaveError discarded the customer's typed figures with no banner at all.
- `let releaseStaleRead: (r: BillingAutoTopup) => void = () => {};`: A trailing GET (the kind removing or promoting a card fires) is in the air…
- `putAutoTopup.mockResolvedValueOnce(rule({ enabled: true, threshold: "25.00", amount: "80.00" }));`: …while the customer saves a new rule, and the PUT resolves first.
- `releaseStaleRead(rule({ enabled: false, threshold: "10", amount: "50" }));`: The old read lands afterwards with the pre-save rule.

## billing-store.test.ts

Organization scoping

A balance is the most misleading thing a UI can show for the wrong tenant: org A's $500 while the user is acting as org B is worse than showing nothing, because it is actionable and wrong.

The acting-organization assertion (D2 / stack note 10)

The account's purchase history (D2 / stack notes 4 and 9)

### `getCredits`

Mock the SERVICE, not fetch — the store's job is org scoping, idempotency, caching and the local deposit record, not URL construction (which billing-service.test.ts covers).

### `attributed`

EVERY METHOD NOW TAKES THE ORGANIZATION FIRST — the org the caller believes it is acting as, which the service checks the gateway's answer against. The stubs drop it and forward only what the assertions are about, so the call-shape assertions below stay about the payload rather than about the plumbing.

`attributed` drives the third argument of `createDeposit`, the scope observer. It defaults to FALSE, which is what an absent `X-Tokevo-Organization-Id` produces — so every test that does not set it is also a test that a gateway predating D2 behaves exactly as it did.

### `@/services/billing-service`

`canonicalAmount` is deliberately NOT stubbed. The store's idempotency depends on "25" and "25.00" naming ONE intent, and an identity stub would let these tests pass while the shipped code minted two keys and charged twice.

### `abandonCurrent`

actAs sets what the GATEWAY would act as.

The billing store's own `orgId` cannot answer that question: a tenant switch calls `set-active` and only THEN reloads, so between the response and the navigation the server has already moved while every in-memory store still names the old organization. Every request the store issues is gated on this.

- `function abandonCurrent(orgId: number) {`: abandonCurrent abandons the record this browser currently holds.

  The action takes the operation key EXPLICITLY — the caller must name the record the customer was shown — so the helper reads whichever copy exists.

### `flush`

flush lets queued microtasks (and the purchase lock) run.

### `fetchCredits`

- `const refusal = Object.assign(new Error("no credit"), {`: A billing refusal carries the code and the top-up pointer that make it actionable. A store that kept only `err.message` would throw both away before the component that needs them ever saw them.
- `getCredits.mockResolvedValueOnce(credits());`: The checkout return announces a credit and then points at the balance. A refresh that failed but resolved anyway let it call a pre-credit figure current.
- `getCredits.mockResolvedValueOnce(credits());`: `lastError` is cleared when the next read starts, so for the duration of a retry the retained figures looked current again and the screen went back to "Billing is active" / "Spendable now" about a balance nobody had managed to re-read.
- `expect(useBillingStore.getState().creditsFresh).toBe(false);`: …and yet the figures held are still the old ones.
- `getCredits.mockResolvedValueOnce(credits({ available: "90" }));`: A failed refresh does not make the last known balance untrue, and blanking the card would replace a slightly stale figure with none at all.
- `let resolveFirst: (v: BillingCredits) => void = () => {};`: The checkout return forces a refresh because the balance has just moved. Swallowing it because the mount's ordinary read was already running is how "Credit added" ended up beside the balance as it was BEFORE the credit.
- `let firstStarted = false;`: Two concurrent reads can answer out of order, and the stale one landing last is the very failure the force exists to prevent.

### `organization scoping`

- `getCredits.mockResolvedValueOnce(credits({ available: "5" }));`: Inside the TTL — which must NOT be honoured across a tenant switch.
- `let resolveA: (v: BillingCredits) => void = () => {};`: The switch happens WHILE org A's read is in flight. Applying it on arrival would paint one org's balance onto another's screen.
- `let rejectA: (e: unknown) => void = () => {};`: An error is as tenant-specific as a balance: org A's 402 must not explain a refusal org B never received.
- `let resolveFirstA: (v: BillingCredits) => void = () => {};`: A → B → A. The org id alone cannot tell these apart: the first A read and the second both belong to org A, so an id-only guard lets the earlier (slower) one land last and paint a stale balance the user then acts on.
- `useBillingStore.setState({ orgId: ORG_A });`: The old shared key made org B's contracted 404 permanently forget org A's purchase.

### `startDeposit`

- `createDeposit.mockRejectedValueOnce(new Error("network"));`: The backend may have created the deposit and lost the response. Retrying with the same key replays it; a new key would be a second purchase.
- `createDeposit.mockResolvedValue({ deposit_id: "dep_1", checkout_url: "https://c" });`: A checkout page the customer walked away from is still payable until it expires, and the in-memory key map does not survive the navigation to the provider and back. "Cancel, then click again" therefore used to start a SECOND session — and paying the retry, then going back and finishing the first, charged twice.
- `useBillingStore.getState().reset();`: Simulate the round trip: the tab reloaded, so nothing is left in memory.
- `getDeposit.mockResolvedValue({ deposit_id: "dep_1", status: "credited" });`: The backend's own status — never a local guess — closes the session.
- `for (const status of ["pending", "paid_pending_credit"]) {`: `pending` is a session still open at the provider and `paid_pending_credit` is money that has arrived and is being applied. Neither authorises starting a second purchase.
- `createDeposit.mockRejectedValue(new Error("network"));`: Each attempt is abandoned explicitly first, because an OPEN one blocks a different amount outright — see the test below.
- `createDeposit.mockRejectedValueOnce(new Error("network"));`: "25" typed by hand and "25.00" from a preset button are the same purchase. Keying the retry on the raw string made the second attempt mint a fresh key — a customer who retried through the other control paid twice.
- `createDeposit.mockRejectedValue(new Error("network"));`: Replaying only on an exact intent match meant editing the amount and pressing the same button opened a SECOND payable session — walking past the "start a separate purchase" decision entirely.
- `await expect(useBillingStore.getState().startDeposit(ORG_A, "25", "USD")).rejects.toThrow();`: The same amount replays the same key, which is the whole point.
- `createDeposit.mockRejectedValueOnce(new Error("network"));`: The POST was issued and its answer never arrived — a timeout, a closed laptop. The backend may well have created the deposit, so the key is written down BEFORE the request; without that, the next attempt after a reload is a second purchase.
- `useBillingStore.getState().reset();`: Nothing survives in memory.
- `vi.stubGlobal("window", {`: That record is the only thing standing between one uncertain attempt and two payable sessions across a reload. A silent failure would leave the customer assuming a protection that is not there.
- `await expect(`: NOTHING IS SENT. Without that record a retry after a reload would be a second purchase, and the customer would find out by being charged twice. Refusing to sell in a browser that cannot remember the attempt is a worse experience and a much better outcome.
- `let resolve: (v: unknown) => void = () => {};`: Single-flighting by "is something running" handed the second caller the first caller's checkout URL — for a different amount, or a different organization's wallet.
- `vi.useFakeTimers();`: A hung POST left `isDepositing` and the single-flight slot set forever: the same intent retried joined a dead promise and every other purchase was refused. The operation key survives, so the retry replays rather than buying a second time.
- `let resolve: (v: unknown) => void = () => {};`: The error that explains it lives only in this page's memory. Without a marker on the record, a reload turns it back into an ordinary replayable session — re-opening a checkout for an organization nobody can name.
- `useBillingStore.getState().reset();`: The reload — landing in the OTHER organization, which is the whole point: the deposit may belong to either, so a block filed under one of them let the reload buy again under the other.
- `await abandonCurrent(ORG_A);`: Abandoning an ordinary session does NOT release it — that block is about a purchase in a possibly different organization, which the customer has not seen. Only its own acknowledgement, naming the id, does.
- `useBillingStore.setState({ orgId: ORG_A });`: Both are written on every change, so when they disagree memory saw the newer write. Preferring storage handed back exactly the record the newer write was trying to replace — a replayable session where a blocked one was meant to be.
- `vi.stubGlobal("window", {`: Storage now refuses writes; the record already in it is the stale one.
- `abandonCurrent(ORG_A);`: Abandoning it must STICK even though the removal cannot be persisted: the stale copy is still sitting in storage.
- `await expect(`: A different amount is now refused for want of reload protection — NOT as "a purchase is already open", which is what resurrecting the stale record would have produced.
- `useBillingStore.setState({ orgId: ORG_A });`: A bare "this org is cleared" flag outranked storage forever, so after this tab abandoned a session a NEWER one persisted by another tab was invisible here — and a second payable checkout could be created for it.
- `store.set(`: Another tab writes its own session for the same organization.
- `await expect(`: This tab must SEE it — a different record is not the one it removed.
- `const held: string[] = [];`: The single-store tests would pass just as happily if `withPurchaseLock` were a no-op, so this one asserts the lock is actually taken and that the whole decide-persist-POST sequence runs inside it.
- `await abandonCurrent(ORG_A);`: Abandoning takes the same lock.
- `store.set(`: Another tab replaces the shared record with a session of its own.
- `await expect(`: Preferring memory blindly let this tab ignore that session entirely and open a second payable one.
- `store.set("tokevo-billing-unverified", JSON.stringify({ depositId: "dep_2" }));`: Another tab acknowledged `dep_1` and recorded `dep_2`. Acknowledging the id this tab still remembers must not delete the entry protecting `dep_2`.
- `useBillingStore.setState({ orgId: ORG_A });`: Wiping the shared record on the strength of tab-local state let a stale tab settling `dep_1` erase an OPEN `dep_2` another tab had written — and the next submission would then be a third payable session.
- `useBillingStore.setState({ orgId: ORG_A });`: Clearing both copies when memory and storage disagreed discarded a purchase nobody had looked at, and the next submission was then a third payable session.
- `store.set(`: Another tab overwrites the shared slot with a session of its own, so the two copies now name different purchases.
- `expect(useBillingStore.getState().pendingPurchase?.depositId).toBe("dep_mine");`: The SCREEN still shows this tab's own purchase — state is a snapshot, and another tab writing storage does not re-render it.
- `await abandonCurrent(ORG_A);`: So abandoning removes THAT one, named explicitly, and leaves the record another tab wrote — which nobody here has looked at — intact. Re-deriving the target at lock time cleared the unseen one instead.
- `useBillingStore.setState({ orgId: ORG_A });`: Read-then-clear as two steps let another tab replace the record in between, so a stale tab settling `dep_1` erased the guard for an open `dep_2` — and the next submission was a third payable session.
- `const taken: string[] = [];`: The terminal path used to run inside a state reducer, where read and clear were two unsynchronised steps. Asserting the lock is taken is what stops that regression: the previous shape passed every other assertion.
- `const otherTab = JSON.stringify({`: Another tab writes its own session while the settle waits for the lock.
- `let resolve: (v: unknown) => void = () => {};`: Releasing the block over a record still sitting in storage would hand back a replayable key for a purchase nobody can attribute.
- `vi.stubGlobal("window", {`: Storage now refuses removals, so the record cannot go.
- `let release: () => void = () => {};`: The check before acquiring the lock can be arbitrarily stale — another tab may hold it while the organization switches underneath — and the POST would then fund the organization the server had moved to.
- `actAs(ORG_A, true);`: …the switch happens while the lock is still being waited on.
- `let resolve: (v: unknown) => void = () => {};`: The reload after the switch usually lands somewhere else. Clearing only the active slot left the originating one with a blocked record, no control to release it, and every purchase refused.
- `useBillingStore.getState().reset();`: The reload lands in the OTHER organization.
- `expect(store.get("tokevo-billing-pending:1")).toBeUndefined();`: …and org A's blocked record went with it.
- `useBillingStore.setState({ orgId: ORG_A });`: A 422 proves nothing was created. Holding the key told the customer their purchase "may exist" and blocked them from correcting the amount.
- `createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });`: …and a different amount is accepted rather than refused as "already open".
- `actAs(ORG_A, true);`: `switchOrganization` calls set-active and only THEN reloads the page. In that window the server is already acting as the new organization while every in-memory store still names the old one — so a purchase issued here would fund the wrong wallet.
- `let resolve: (v: BillingCredits) => void = () => {};`: A read discarded because a switch had begun used to leave `isLoading` set. If the switch then FAILED, nothing re-triggered the effects and nothing was in flight to finish: a spinner forever.
- `actAs(ORG_A, false);`: …and fails, leaving us where we were
- `let resolve: (v: unknown) => void = () => {};`: The billing slice moved to another org while the POST was in flight, but the GATEWAY is still acting as ORG_A — so the purchase's owner is known. The record must not be filed under whichever org the slice happens to hold, and must not be dropped: it is the only pointer this browser has.
- `let resolve: (v: unknown) => void = () => {};`: The gateway can process `set-active` before the deposit POST, so the purchase may belong to the organization the server moved to. Filing it under either one would be a guess about whose money this is, and opening its checkout would take payment for a tenant nobody chose.
- `let resolve: (v: unknown) => void = () => {};`: A double click, two mounted forms, a StrictMode double-invoke: one purchase, not two.
- `createDeposit.mockResolvedValue({ deposit_id: "dep_1", checkout_url: "https://c" });`: What `createDeposit` answers is the checkout session, not a purchase.

### `the gateway's tenant assertion`

- `attributed = true;`: THIS IS THE GAP CLOSING. The block exists because nothing could confirm a purchase's tenant after the fact: a switch beginning while the POST was in flight meant the deposit might belong to the organization the server had moved to, so it was filed nowhere and the customer was told to call support. When the RESPONSE asserts the tenant, there is nothing left to be unsure about — `actingAs` is only this client's belief about a value it does not own, and the header is the gateway's own word about the request it actually served.
- `actAs(ORG_A, true);`: a switch begins while the POST is in flight
- `expect(store.get("tokevo-billing-deposits:1")).toBe(JSON.stringify(["dep_1"]));`: …and it is filed under the organization the gateway named.
- `attributed = false;`: FAIL-SOFT ON ABSENCE, and that means the old narrowing has to stay: an older gateway sends no header, so the switch-in-flight case is exactly as uncertain as it was before D2 and gets exactly the same block.
- `useBillingStore.setState({ orgId: ORG_A });`: The purchase exists, for an organization the customer did not choose. It is the same predicament as the switch above and worse only in that it is now certain — so it takes the same browser-wide block, carrying the id off the response body so support has something to work from.
- `expect(store.get("tokevo-billing-deposits:1")).toBeUndefined();`: The stray purchase is NOT filed under this organization: it is not this organization's.
- `useBillingStore.setState({ orgId: ORG_A });`: A 2xx whose body was truncated is the expensive case: a purchase was created for a tenant nobody here can name AND its id was withheld. Filing no block because there was no id to put in the message would leave that purchase with nobody chasing it and this browser free to buy again.

  The block is filed WITHOUT an id, which reads poorly and is still the right trade.
- `createDeposit.mockClear();`: …and the block is real: the next purchase is refused until it is acknowledged.
- `useBillingStore.setState({ orgId: ORG_A });`: A 422 is the backend declining outright — under whichever tenant it ran as — so there is no purchase anywhere to attribute and no reason to wedge the browser over one. The mismatch is reported on its own, the pending record is cleared like any other definitive refusal, and a corrected amount can be tried immediately.
- `createDeposit.mockResolvedValueOnce({ deposit_id: "dep_2", checkout_url: "https://c" });`: …and a different amount is accepted rather than refused as already open.
- `useBillingStore.setState({ orgId: ORG_A });`: THE STATUS DECIDES, NEVER THE ID. A refusal body that references a deposit id is a reference, not a creation — a 422 declined the request under whichever tenant processed it, so nothing exists to attribute, and blocking on the id's presence would wedge the whole browser over a purchase that provably was not made.
- `useBillingStore.setState({ orgId: ORG_A });`: A header that is present and malformed means the channel that names the tenant is broken, which is not evidence that the answer is ours.

### `loadDeposits`

- `useBillingStore.setState({ orgId: ORG_A });`: The whole point of the endpoint: a purchase made on a phone, by a colleague, or before a cache clear is in the list and was never in the local record.
- `expect(getDeposit).not.toHaveBeenCalled();`: The single-deposit read is not used to build the history any more.
- `useBillingStore.setState({ orgId: ORG_A });`: `depositsListed` is still false while the first read is outstanding, so the already-loaded check cannot catch an effect replay — and two reads that both issue let the token discard whichever answered first. A successful list replaced by a transient failure drops the screen to the local-record fallback while a perfectly good answer sits unread.
- `useBillingStore.setState({ orgId: ORG_A });`: The same reasoning as loadDeposit's force: an explicit retry that joins a dead promise does nothing, forever.
- `useBillingStore.setState({ orgId: ORG_A });`: A slice whose last list read failed is not "already loaded" — the retry button has to be able to try again.
- `useBillingStore.setState({ orgId: ORG_A });`: A 503 on the list must not render as "no purchases" — that is the exact claim this endpoint was added to stop this screen from making. What this browser wrote down is still true and still readable.
- `expect(state.depositOrder).toEqual([]);`: The order stays EMPTY: the account's list is not what is on screen, and pretending the local ids came from it is the blending this refuses.
- `useBillingStore.setState({ orgId: ORG_A });`: The checkout landing reads the same deposit by id at the same moment. A page issued first can answer last with the older state, and a stale `pending` replacing a fresh `charged_back` is the direction that reassures wrongly.
- `expect(useBillingStore.getState().depositOrder).toEqual(["dep_1"]);`: The ORDER still names it: the row is the account's, only the snapshot is this client's newer one.
- `useBillingStore.setState({ orgId: ORG_A });`: The customer paid on another device. Nothing else here would ever re-read that deposit, and the browser would go on guarding a session the provider settled hours ago.

### `loadMoreDeposits`

- `expect(listDeposits.mock.calls[1][0]).toMatchObject({`: BOTH halves of the cursor travel, together. Half a keyset silently means "start again from the newest", which repeats rows.
- `expect(useBillingStore.getState().depositsCursor).toBeNull();`: A short page is the END of the history — the service publishes `next` only for a full one — so there is nothing more to offer.
- `useBillingStore.setState({ orgId: ORG_A });`: They were read successfully and are still true; only the attempt to reach further back failed. The cursor survives so it can be pressed again.

  AND THE FAILURE IS NOT RECORDED AS A LIST FAILURE. That distinction is load-bearing rather than tidy: the screen falls back to this browser's local record when the account's list could not be read, so folding the two together would throw away the pages the customer is looking at and replace the account's history with whatever this browser remembered.
- `useBillingStore.setState({ orgId: ORG_A });`: The success path already checks cursor freshness; the failure path has to as well, or an old page-two failure lands as "earlier purchases could not be loaded" over a list that was just reloaded successfully — an error about a page nobody asked for.
- `listDeposits.mockResolvedValueOnce({`: A forced first-page reload replaces the whole list (and its cursor).
- `useBillingStore.setState({ orgId: ORG_A });`: The flag is not request-owned by nature, so ownership has to be imposed: page 2 for cursor A is in flight, a forced reload installs cursor B and clears the flag, a page 2 for B starts and sets it again — and then A settles. "Clear the flag and go" would re-enable the control while B is still running, inviting a duplicate request.
- `let rejectA: (e: unknown) => void = () => {};`: Page 2 for cursor A hangs.
- `listDeposits.mockResolvedValueOnce({`: A forced reload replaces the list and installs cursor B.
- `let resolveB: (v: unknown) => void = () => {};`: Page 2 for cursor B starts and is still running…
- `rejectA(Object.assign(new Error("down"), { status: 503 }));`: …when A finally fails. It must touch NOTHING: not the flag B holds, not the error slot.
- `useBillingStore.setState({ orgId: ORG_A });`: A reload of the first page while page 2 was in flight replaces the whole order; appending the old page 2 underneath the new page 1 would produce a history that never existed.

### `loadDeposit`

- `for (const status of [403, 503, 500]) {`: A 403 or a 503 does not mean the purchase is gone, and forgetting it would hide a real purchase from its owner permanently.

### `adoptDeposit`

- `actAs(ORG_B);`: The return URL is still in the address bar and the user switched tenant. Filing the id first meant another organization's purchase landed in this one's local record — permanently, since only a 404 removes an entry.
- `expect(adopted?.status).toBe("credited");`: THE ROW IT READ, not a flag: the caller has to render the answer it was given, never whatever a later sweep leaves in the map for the same id.

### `loadRememberedDeposits`

- `useBillingStore.setState({ orgId: ORG_A });`: The checkout landing and the history sweep ask for the same id at the same moment. Two requests can answer out of order, and a stale `pending` overwriting a fresh `charged_back` makes the screen describe a moment that has passed — in the direction that reassures.
- `useBillingStore.setState({ orgId: ORG_A });`: A retry deliberately bypasses the single-flight entry, so two reads of the same deposit run at once. If the one it bypassed answers last, a stale `pending` replaces a fresh `charged_back` — the direction that reassures wrongly.
- `useBillingStore.setState({ orgId: ORG_A });`: Sequence numbers order issuance, not observation: a forced read issued second can reach the backend first and return the older snapshot. Deciding on sequence alone discarded a `charged_back` in favour of a `pending` the backend had produced earlier.
- `resolveSecond({`: The LATER-ISSUED read comes back with the EARLIER snapshot.
- `useBillingStore.setState({ orgId: ORG_A });`: `Date.parse` truncates to whole milliseconds, so two RFC3339 instants in the same millisecond compared equal and the decision fell back to request order — the very fallback the timestamp comparison exists to avoid.
- `useBillingStore.setState({ orgId: ORG_A });`: Wiping every mark at the start of a retry turned known-unreadable rows green again for the duration of the request — the reassuring answer, shown precisely while nobody could confirm it.
- `useBillingStore.setState({ orgId: ORG_A });`: Identity of the array is not a batch identity: a mount/effect replay starts two sweeps over the SAME array, and the older one then passes an identity check and clears "loading" while the newer is still outstanding — hiding the incomplete-list warning behind a table that looks finished.
- `const ids = useBillingStore.getState().rememberedDepositIds;`: The list is newest-first and IDENTICAL for both sweeps.
- `expect(useBillingStore.getState().depositsLoaded).toBe(false);`: The OLDER sweep has finished its own work and must not claim the list is complete: the newer one is still reading dep_1.
- `useBillingStore.setState({ orgId: ORG_A });`: The credits flag is not the deposits flag: once the balance lands, a screen keyed on it says "no purchases" while the reads are outstanding.
- `useBillingStore.setState({ orgId: ORG_A });`: A 503 on every id rendered an empty table announcing "no purchases started" — a claim, and a false one.
- `useBillingStore.setState({ orgId: ORG_A });`: An older batch finishing after a newer one started would otherwise clear "loading" while the newer reads are still outstanding, hiding the incomplete-list warning.
- `useBillingStore.getState().rememberDeposit(ORG_A, "dep_2");`: A new purchase arrives, so the id list — and therefore the batch — is new.

### `rememberDeposit`

- `store.set("tokevo-billing-deposits:1", "not json");`: Quota, privacy mode, or a value some other build wrote. It is a convenience; the purchases it points at are unaffected.

## guardrail-store.test.ts

### `svc`

Mock the SERVICE, not fetch: the store's job is organization scoping, late response handling and immutable patches.

### `guardrail store scoping`

- `await useGuardrailStore.getState().loadOverview(ORG_A);`: Cached: a second load without force does not refetch.

### `guardrail store writes`

- `svc.overview.mockReturnValue(new Promise(() => {}));`: The refetch a write triggers stays pending, so it never races the assertions.

## org-features-store.test.ts

### `files the boot prefetch under the organization the server names, and a keyed load joins it`

- `await Promise.all([useOrgFeaturesStore.getState().load(7), prefetch]);`: The organization list answers while the prefetch is still in flight.

## organization-store.test.ts

### `listMine`

Mock the service so the store can be tested without the network.

### `removeItem`

Stubs for the browser globals the store touches on switch (node test env).

## platform-rbac-store.test.ts

Org-scoped checks

The flattened `permissions` set is right for nav visibility — the backend re-authorizes every call, so the worst case is a tab that answers 403 — and WRONG for a control claiming a capability in a specific organization.

### `myPermissions`

Mock the service the store depends on so importing the store does not pull the real rbac-service (and its transitive graph) into the test.

### `snapshot`

snapshot builds the /v1/me/permissions payload shape the store reads: one assignment per (scope, role) and a permission bucket keyed "scopeKind:id".

### `usePlatformRbacStore.loadPlatformAccess`

- `it("ignores the retired manager role rather than ranking it", async () => {`: manager was retired at every scope by the schema. A snapshot cannot contain it any more, but a stale client or a replayed fixture can, and the store must not resolve a role it no longer models. Unranked names contribute nothing rather than being mapped to their nearest neighbour.
- `await usePlatformRbacStore.getState().loadPlatformAccess();`: within TTL, not forced

### `orgHas`

THE SHIPPED SELECTOR, not a copy of it. The hook cannot be called outside React, so `useOrgPermission`'s rule is exported as a plain function and called here — a test that reimplements the rule passes just as happily against a regression to the flattened set, because it is testing itself.

### `scopedPermissions`

- `expect(orgHas("org.billing.manage", 2)).toBe(false);`: The same grant must NOT enable the purchase control in another org, where the gateway would refuse the write.
- `expect(usePlatformRbacStore.getState().permissions.has("org.billing.manage")).toBe(true);`: …while the flattened view still sees it, which is why the flattened view is not what a write control asks.
- `expect(orgHas("org.billing.manage", 1)).toBe(false);`: A button that appears a moment late is a far smaller problem than one promising something the backend will refuse.

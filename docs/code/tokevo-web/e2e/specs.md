# tokevo-web/e2e/specs

## auto-topup.mjs

Auto top-up: with a default card on file, set threshold and amount, turn it on, and the screen shows the GROSS the card will be charged.

### `autoTopup`

- `await resetWallet(token);`: A known wallet: the assertions below are about the rule this spec sets, not about whatever the previous run left saved.
- `const hasDefault = await waitFor(`: A default card is a precondition; add one through the stub if none exists.
- `await clickTestId(page, "auto-topup-disable");`: Leave the rule OFF so the cards spec can remove the last card later.

## billing-nav.mjs

The Billing entry is on the rail, in its Organization group, for a caller who holds org.billing.view in the active organization, and links to the unified usage workspace. It starts from the caller's own Account page: the rail is the same on every signed-in page.

### `billingNav`

- `const link = await waitFor(page, (p) => p.$('a[href="/settings/billing"]'), 15_000);`: The rail item exists (fail-closed: it appears once the RBAC snapshot lands).
- `const text = await waitFor(`: The balance card or an honest banner — never a blank screen.
- `await page.click('main a[href^="/analytics"]');`: Billing links to the shared usage workspace with explicit org context.
- `` await page.goto(`${config.webUrl}/settings/billing?tab=spend&range=30d`, { waitUntil: "domcontentloaded" }); ``: Historical Spend bookmarks keep their caller audience and time range.

## cards.mjs

Saved cards: add through the stub adapter → the row appears (default badge on the first card) → make another one default → remove.

### `cards`

- `await resetWallet(token);`: A known wallet: auto top-up off (so the last-card removal at the end can succeed) and no saved cards (so "the card that was just added" is unambiguous even though every stub card is a Visa ending 4242).
- `const nonDefault = rows.find((r) => !r.isDefault);`: Make a non-default card the default.
- `const victim = promoted.find((r) => !r.isDefault);`: Remove the card that is now NOT the default.

## parked-deposit.mjs

A PARKED PURCHASE MUST NOT RENDER AS AN ORDINARY PENDING ONE.

When the billing sweep exhausts its retries it \*parks\* a deposit: it stops trying and hands the payment to a human. On the wire that is `needs_attention` + `needs_attention_since` (E5). Before this build read them, a parked purchase was byte-identical on screen to one thirty seconds old — the history row said "pending", the return leg promised the balance would update by itself, and the one customer whose money had definitely left their account was told to wait.

The park cannot be produced through the API: it is what the sweep does after its retry budget runs out, and waiting that out is not a test. So this spec creates a real deposit through the gateway, leaves it unpaid, and parks it with one UPDATE through the compose database — then asserts what the page says. It FAILS, rather than skipping, when that database is not reachable: the first draft skipped, the runner counted the skip as a pass, and the suite went green with the render check never run — which is worse than not having the spec. Every spec here already needs the compose stack.

### `psql`

psql runs one statement in the compose database, or throws.

### `parkedDeposit`

- `const token = await bootstrapSession(page);`: bootstrapSession returns the session token AND makes the tab authenticated, which the page assertions below need anyway.
- `` const key = `e2e-parked-${Date.now()}`; ``: A REAL DEPOSIT, through the real route. Parking a fabricated row would test the presenter against a shape the service never produces.
- `let out;`: Left UNPAID on purpose: pending is the status a park actually happens to.

  THIS DOES NOT SKIP WHEN THE DATABASE IS UNREACHABLE, and the first draft of this spec did. A skip that the runner counts as a pass is worse than no spec: the suite went green while the render check had not run, which is the same failure the Go billing job spends a `grep -q -- '--- SKIP'` guarding against. Every spec in this suite already requires the compose stack, so an unreachable compose database is a broken environment, not a lighter one.
- `` const dto = await api(token, "GET", `/v1/billing/deposits/${depositId}`); ``: The service must say so before the page can. Asserting the DTO here is what separates "the page does not render the flag" from "the flag never arrived".
- `const badge = await waitFor(`: The row's own badge, found by test id rather than by reading the badge text, so a copy change does not fail this and a MISSING badge does.
- `` await page.$eval(`[data-deposit-id="${depositId}"]`, (el) => ``: SCROLLED INTO VIEW BEFORE THE SHOT. The app scrolls an inner container rather than the document, so `fullPage: true` captures the viewport and a screenshot named "01-history-row" showed everything except the history row — an artifact a human is supposed to check, that could not be checked.
- `` await page.goto(`${config.webUrl}/settings/billing?deposit=${depositId}`, { ``: THE RETURN LEG IS THE WORSE HALF. A customer arriving back from the payment page reads a banner, and for a parked deposit the old banner promised the balance would update within a minute.

## topup.mjs

A purchase through the STUB adapter: quote → pay in place → the return leg re-reads the deposit → the balance rose by the PRINCIPAL → the history row carries a receipt link.

### `topup`

- `const newCard = await page.$('[data-testid="deposit-card-picker"] input[value="new"]');`: A saved card may be pre-selected from an earlier run; pay with a NEW card so the Payment Element leg is the one exercised.
- `await waitFor(page, (p) => /[?&]deposit=/.test(p.url()), config.timeoutMs);`: The in-place confirm ends in a navigation to ?deposit=\<id>.
- `const credited = await waitFor(`: The webhook may lag the browser. Wait for the SERVICE to say credited, then reload so the landing re-reads it.
- `const after = await api(token, "GET", "/v1/billing/credits");`: The balance rose by the principal (the fee is not credit).
- `` const row = await waitFor(page, (p) => p.$(`[data-deposit-id="${depositId}"]`), config.timeoutMs); ``: The history row and its receipt link.

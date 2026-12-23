# tokevo-admin/src/components/admin/models: tests

## catalog-model.test.ts

### `displayToMicro`

- `expect(displayToMicro("per_1k_prompt_tokens", "0.29")).toBe(290);`: 0\.1 + 0.2 style float error must not appear.

### `model attribute drafts`

- `const padded: CatalogModel = {`: Stored values with whitespace and an id the form's validation would refuse: none of it is the operator's edit, so none of it may be sent or validated.
- `const edit: { [K in keyof AttributesDraft]: AttributesDraft[K] } = {`: An edit of each field the dialog has.

### `latest request guard`

- `const token = latest.begin();`: Preview asked for draft A.
- `latest.invalidate();`: The admin edits the draft while it is pending.

### `readSellPriceTarget`

- `expect(svc.listSellPrices.mock.calls).toEqual([[1]]);`: Exactly the model's history, and nothing else.
- `expect(svc.getModel.mock.calls).toEqual([[1]]);`: Exactly the model's detail, and nothing else.

## conflict-codes.test.ts

### `core`

The price editor tells a "the price changed meanwhile, reload" 409 apart from the write's other 409s by the server's error code. The codes are the backend's platform error UUIDs, so a renamed one there would silently turn the reload notice into a bare error: this pins them to the Go sources in the same repository.

## model-detail.review.test.tsx

The Models area through the mounted page and dialogs. Every service call is a test double, so each interleaving the review names is driven by hand with deferred responses.

### `model page reads and writes overlap safely (P2-5)`

- `const preWrite = deferred<CatalogModelDetail>();`: A refresh is in flight; it read the model before the edit below.

### `a stale sell-price editor (P2-6, P3-9)`

- `svc.listSellPrices.mockRejectedValueOnce(new Error("history down"));`: The history read fails: the editor must not close on the old price.
- `svc.listSellPrices.mockResolvedValue(history("h2", 42));`: Retry succeeds: the editor stays open, refilled from version 42, and the next save is conditional on that version.

### `mapping a discovered row: create or remap (P2-3)`

- `expect(within(dialog).queryByText("up-z")).toBeNull();`: Only offerings on the row's provider are offered as remap targets.

### `offering confirmations are made for the upstream id they opened on`

- `svc.getModel.mockImplementation(async (id: number) =>`: Meanwhile another administrator remapped the offering to up-b.

### `staleOverrideEditor`

Opens offering 9's override editor and has its save refused as stale.

### `republished`

The override as another administrator left it: version 13, a new price and upstream id.

### `expectSavedAsReloaded`

Saves the reloaded editor and checks the save is made for what its own reload read (version 13, upstream up-c, its price).

### `a stale editor's reload reads its own scope and never closes the editor`

- `const buttons = within(dialog).getAllByRole("button");`: The one button left is the footer's Close.
- `const reloadRead = deferred<CatalogModelDetail>();`: The reload's own read fails, but a newer read (the Refresh button's) succeeds and leaves the store "ready": the editor must not trust it.
- `providerModels.listProviderModels.mockResolvedValueOnce({`: The offering was linked to a model meanwhile: it is no longer a row with no model.

### `a remap choice survives a refresh that drops its target`

- `rerender(<MapOfferingDialog {...props} offerings={[]} />);`: The parent's refresh no longer lists offering 9.
- `await user.click(within(dialog).getByRole("radio", { name: "A new offering" }));`: A deliberate new choice enables it again.
- `rerender(`: Offering 9 returns unchanged: the choice still waits for a new pick.
- `rerender(`: Offering 9 returns, now forwarding to up-c: the choice stays invalid.
- `await user.click(within(dialog).getByRole("radio", { name: /existing offering up-c/ }));`: A new selection of the offering as it is now enables it.
- `rerender(`: It comes back to up-a: the choice still waits for a new pick.

### `the attributes editor sends only what its operator changed`

- `const theirs = (): CatalogModelDetail => ({ model: { ...model(1), description: "Theirs" }, offerings: [] });`: Another administrator's save, delivered by a refresh while the editor is open.

### `the attributes editor compares and sends the operator's raw text`

- `const indented = "    code\n";`: A description whose leading and trailing whitespace is significant.

### `the attributes editor sends only fields the operator changed, for every field`

- `const stored = { public_id: " m-1 ", family: "  previewmodel  " };`: A stored public id and family with whitespace nobody typed in this editor.

## price-editor.test.tsx

### `apiError`

An error as fetchJsonWithAuth throws it (ApiError's status and code).

### `a sell-price save is conditional on the version the editor opened`

- `for (const code of PRICE_VERSION_CONFLICT_CODES) {`: A concurrent writer of the key won past the optimistic check: the repository's ErrPriceVersionConflict is the same reload case.
- `await expect(saveSellPrice(failing(apiError(409, "other", "would route unbillable")), 7, draft)).resolves.t...`: Another 409 of the same write (routing left unbillable) is not stale.

### `every sell-price write path is conditional on the version its caller read`

- `const refreshed = defaultPriceTarget({ default: [version(42, 120, true), version(41, 100, false)] });`: A refresh that lands while the editor is open yields a new target; the one the editor opened on is unchanged, draft and version together.

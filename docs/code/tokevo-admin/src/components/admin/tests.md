# tokevo-admin/src/components/admin: tests

## providers-management.test.tsx

What the Edit Provider dialog sends. A wrong address here sends the provider's key to the wrong host, so the whole request body is pinned.

## traffic-limits-model.test.ts

### `COOLDOWN`

The shipped INFERENCE_COOLDOWN_MAX, in the unit the form edits.

### `fieldError`

- `expect(fieldError("", "concurrent", BOUNDS)).toMatch(/Required/);`: Zero means UNLIMITED. If clearing a box saved as 0, backspacing over a limit would remove it and the form would report success.
- `expect(fieldError("1000001", "rpm", BOUNDS)).toBeNull();`: The ceilings differ per dimension: an rpm value that is fine would be over the limit for concurrency.

### `splitOverrideKey`

- `const parsed = splitOverrideKey("mystery:9");`: Dropping it on load would delete the stored override on the next save.

### `validateDraft`

- `expect(policy).toEqual({`: Plus the enforcement block, which is always sent — see "ALWAYS sends the block" below for why leaving it out would be unsafe.
- `const draft = draftOf(POLICY);`: `organization:organization:42` would store cleanly and match nothing.
- `const draft = draftOf(POLICY);`: Without this the later row silently wins and one of the two edits is lost.

### `diffPolicy`

- `const next = { ...POLICY, user: { concurrent: 8, rpm: 0, tpm: 5000 } };`: "600 -> 0" reads like a lockout; it is the opposite.
- `const current: TrafficPolicy = {`: Deleting the row does not block the target; it returns it to the scope default, which may be far higher or lower than the override.

### `draftFingerprint`

- `const edited = draftOf(POLICY);`: This is the whole point: an invalid draft parses to no policy, so a policy-level comparison would report "unchanged", grey out Save, and leave the operator unable to reach the message saying what is wrong.

### `cooldownError`

- `expect(cooldownError("0", BOUNDS)).toMatch(/At least/);`: Outside this range the value is stored, echoed back, and then clamped away by the router — the field would lie about what is in force.

### `the cooldown inside a draft`

- `const draft = draftOf(POLICY);`: One Save writes two settings. Returning a policy alongside a rejected cooldown would let the caller store half of the operator's intent.
- `const edited = draftOf(POLICY);`: The limits are untouched here; if the fingerprint ignored the cooldown, Save would stay greyed out and the field would be unusable.

### `enforcement switches`

- `const draft = enforcementToDraft(undefined);`: The default on a deployment that has never touched this. Reading a missing field as "off" would show admission control disabled on a platform that has it fully on — and then save that back.
- `const { policy } = validateDraft(draftOf(POLICY), BOUNDS);`: validateDraft builds the body. If it omitted enforce when nothing was disabled, a save from a page whose switches were off would turn them back on without saying so.
- `const next: TrafficPolicy = {`: Switching enforcement off is the most consequential thing this page can do; it must not scroll away below a list of limit changes.

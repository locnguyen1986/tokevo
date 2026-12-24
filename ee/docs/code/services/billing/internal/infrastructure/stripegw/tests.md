# ee/services/billing/internal/infrastructure/stripegw: tests

## band_test.go

### `durationSeconds`

durationSeconds keeps the TTL table below readable as plain seconds.

### `TestBandMismatchRefusesBoot`

TestBandMismatchRefusesBoot is the boot-check gate.

Both directions are fatal, and the test asserts the MESSAGE names the consequence rather than merely saying "mismatch": an operator woken by this needs to know which way round the danger runs, because the two remedies are opposite (roll back the deployment vs rotate the key immediately).

### `TestUnreadableKeyRefusesBoot`

TestUnreadableKeyRefusesBoot pins the ONE place this diverges from the donor.

The donor returned nil for an unreadable key prefix, because its key came from an encrypted database column through a FAIL-OPEN decryptor, so "unreadable" usually meant ciphertext and it had a separate warning for that. Ours comes from the environment: an env var that does not look like a Stripe key has no other explanation, and passing it through would mean discovering it when a customer tries to pay.

### `TestUndeclaredBandRefusesBoot`

TestUndeclaredBandRefusesBoot pins that there is NO default in either direction. Guessing "test" lets a live key into a test deployment; guessing "live" does the reverse.

- `if err := VerifyBandAgainstKey("", "sk_live_abc"); err == nil {`: An empty band reaching the verifier is refused too, so a caller that skipped ParseBand cannot slip past.

### `TestNewRefusesAMismatchedGateway`

TestNewRefusesAMismatchedGateway pins that the check is inside the constructor, so there is no way to build a gateway that skipped it.

### `TestSessionTTLIsBoundedByStripesWindow`

TestSessionTTLIsBoundedByStripesWindow pins that a misconfigured TTL is a boot failure rather than a per-purchase 400 from the provider.

## baseurl_test.go

### `bandKey`

bandKey builds a band-shaped fake credential.

ASSEMBLED RATHER THAN WRITTEN OUT, and that is the whole reason it exists. These tests have to pass a LIVE-shaped key — their subject is that a live credential is refused an API override — so the value cannot be reworded into something harmless. Written out it is credential-SHAPED, and a secret scanner is right to flag it; the alternative was a permanent allowlist entry for a value that appears only in tests, which someone then maintains forever and which makes the next real key of that shape slightly harder to see.

### `TestBaseURLIsRefusedOnTheLiveBand`

TestBaseURLIsRefusedOnTheLiveBand pins the half that makes the override safe to ship at all.

A gateway that both declares `live` and redirects the API has exactly one meaning — real customer money asked to move against something that is not Stripe — and no legitimate use. It is refused at CONSTRUCTION rather than at call time: a gateway that exists is one something will eventually use, and the failure it prevents is not recoverable by the caller.

- `if _, err := New(Config{`: The case the override exists for.
- `if _, err := New(Config{SecretKey: bandKey("live"), Band: BandLive}); err != nil {`: A live credential with no override is untouched.

## expansion_test.go

### `TestUnexpandedChargeStubKeepsTheCredentialBand`

TestUnexpandedChargeStubKeepsTheCredentialBand pins the expansion rule: an ID-only `*stripe.Charge` — what the SDK materializes for an UNEXPANDED `"charge": "ch_..."` — must never override the credential-derived band with its zero-value Livemode. On live credentials that zero value read a live refund as test mode: a false cross-band refusal that strands a bound refund.

## mapping_test.go

The MP-7 mappings: Stripe's words onto the domain's states. The domain never parses these words; this package is the only place they appear.

### `TestClassifyCarriesTheDomainAction`

TestClassifyCarriesTheDomainAction pins MP-6: a payment-method event carries an explicit attach/detach action, so the drain never has to know a provider's event names.

- `if class.ReReadRequested || class.StatusHint != billing.PaymentFailed || class.FailureCode != "card_decline...`: Stripe's intent does not outlive a failed attempt the way Airwallex's does (MP-16 is the other adapter's rule): a failure is a STATUS, not a re-read.

### `TestVerifyWebhookRefusesWithoutASecret`

TestVerifyWebhookRefusesWithoutASecret pins presence-gates-mounting's assertion at the adapter.

## receiptfacts_test.go

### `TestReceiptFactsComeOnlyFromAnExpandedCharge`

TestReceiptFactsComeOnlyFromAnExpandedCharge pins the guard on applyChargeReceiptFacts. An unexpanded charge is an id-only stub; the first guard let one through whenever it carried a receipt URL, and then read the card facts off a nil PaymentMethodDetails as empty strings — receipt facts that were half a stub. Created is the discriminator, alone.

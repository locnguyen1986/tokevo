# tokevo-services/services/contract/serviceauth: tests

## jwks_client_test.go

### `validJWKSDocument`

validJWKSDocument produces a JWKS document with one Ed25519 key and returns it as both the bytes and the parsed kid/pub.

### `TestJWKSClient_Refresh_RejectsOversizeBody`

- `huge := strings.Repeat("x", (1<<20)+16)`: Serve >1 MiB of garbage to trigger the LimitReader cap.

### `TestJWKSClient_ConcurrentRefreshCoalesces`

- `time.Sleep(20 * time.Millisecond)`: slow enough to overlap callers
- `if got := atomic.LoadInt32(&hits); got > 2 {`: Without coalescing each goroutine would hit the server; with the refreshMu serialization the first call populates the cache and the rest short-circuit. We accept up to 2 hits to be robust against scheduler races at the boundary of the time window.

### `rotatingGateway`

rotatingGateway answers with the current kid's key and counts the requests.

### `TestJWKSClient_UnknownKidsCannotFloodTheGateway`

- `if g.hits < 2 || g.hits > 12 {`: Ten seconds of junk: at most one fetch a second, plus the first.

### `TestJWKSClient_AcceptsTheFirstRequestAfterAFailedStart`

A service can start before the gateway. Its first fetch fails, and the first request, moments later, must still be accepted.

## revocation_snapshot_test.go

### `fakeClock`

A clock the tests move by hand, so staleness is asserted rather than waited for. Every test below would otherwise be a sleep.

### `TestSnapshotAnswersFromTheLoadedSet`

The whole point of the type: a jti in the store is refused, one that is not is admitted, and neither answer costs a round trip.

### `TestFirstLoadFailureRefusesToStart`

A process that has never read the set cannot tell an empty set from an unreachable one, so it must not start. This is the assertion that stops the type from silently degrading to the permissive behaviour it replaces.

### `TestStaleSnapshotFailsClosed`

Sustained refresh failure must stop admitting tokens, and the error has to be the one pkgdelegation's verifier recognizes as "unavailable" so it fails closed rather than surfacing a 500.

- `clock.advance(11 * time.Second)`: Refreshes are now failing; move past the staleness bound without any succeeding.

### `TestStaleSnapshotStillReportsKnownRevocations`

A revoked jti does not become un-revoked, so a positive answer stays valid even when the snapshot has gone stale. Returning an error here instead would turn a store outage into an outage that also ADMITS nothing while forgetting what it already knew — strictly worse than answering.

### `TestEmptyJTIIsRefused`

An empty jti is not "a token that happens not to be revoked" — it is a credential with no kill switch, and admitting it defeats the mechanism.

### `TestRecoveryClearsStaleness`

A refresh that fails and then succeeds must clear the staleness, so a blip does not need a restart.

### `TestRefreshMustBeShorterThanStaleness`

StaleAfter \<= Refresh would declare the snapshot stale before the first refresh could run, which is a configuration that can only ever fail closed.

### `TestStartRefreshesInBackground`

The background refresher must pick up a change without anyone calling reload.

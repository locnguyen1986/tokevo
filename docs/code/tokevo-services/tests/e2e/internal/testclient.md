# tokevo-services/tests/e2e/internal/testclient

## client.go

Package testclient is the shared HTTP harness for tokevo end-to-end suites. It centralizes:

- env-driven configuration (gateway URL, access token, direct service URLs)
- a shared \*http.Client + base URL
- typed makeRequest helpers (with auto Authorization header)
- assertion / parsing helpers
- cleanup tracking (LIFO delete-on-finish)

Each suite calls Setup() in its TestMain. After that, the package-level state (BaseURL, GatewayURL, AccessToken, HTTPClient) is read-only.

### `BaseURL`

Package-level state populated by Setup().

- `BaseURL     string`: primary entry point (defaults to gateway)

### `GatewayURL`

- `GatewayURL  string`: explicit gateway URL when distinct from BaseURL

### `AuthURL`

- `AuthURL     string`: optional direct Auth URL

### `AccessToken`

- `AccessToken string`: shared bearer (JWT or API key)

### `TestRunID`

- `TestRunID   string`: unique prefix for resources created during the run

### `HTTPClient`

- `HTTPClient  *http.Client`: shared client with 30s timeout

### `cleanupEntry.url`

- `url    string`: absolute URL, since some cleanups hit direct service URLs

### `Setup`

Setup initializes the package-level state. Call once from TestMain. If authentication fails it prints a warning but does not exit — tests that depend on auth should call SkipIfNoAuth.

### `RunSuite`

RunSuite is the canonical TestMain body for boundary suites:

```text
func TestMain(m *testing.M) { os.Exit(testclient.RunSuite(m)) }
```

It performs Setup() before the suite, then Teardown() after, and returns the exit code so callers stay one-liners. Suites that need custom setup can still call Setup/Teardown directly.

### `Teardown`

Teardown runs registered cleanups in LIFO order. Call from TestMain after m.Run(). Errors are logged to stderr but never fail the suite.

### `TrackForCleanup`

TrackForCleanup registers a path (relative to BaseURL) to be deleted when the suite finishes.

### `TrackURL`

TrackURL is like TrackForCleanup but takes an absolute URL — useful for cleaning up resources created against a direct service URL.

### `SkipIfNoAPI`

SkipIfNoAPI skips the test when the gateway healthz is unreachable.

### `SkipIfNoAuth`

SkipIfNoAuth skips when no access token is set.

### `SkipIfNoDirect`

SkipIfNoDirect skips when the given direct URL env var is empty — used by tests that need to talk straight to a downstream (e.g. to verify the gateway-minted JWT is what makes the request authorized).

### `Get`

Get / Post / Put / Delete / Patch perform an HTTP request against BaseURL+path with the shared access token. Returns the response and body bytes; the body is fully read and closed.

### `DoURL`

DoURL hits an absolute URL (gateway or direct service) without prepending BaseURL. Useful for boundary tests that talk to a service directly to verify their middleware.

### `DoWithToken`

DoWithToken overrides the bearer token for this single call. An empty `token` sends the shared access token; "-" sends none.

### `Do`

Do is the lowest-level helper. method/url/body are required; token overrides AccessToken when non-empty, or sets no token when "-" is passed (anonymous request).

- `req, err := http.NewRequestWithContext(context.WithoutCancel(t.Context()), method, url, r)`: t.Context() is canceled before cleanups run, and cleanups call this too.
- `case token != "":`: anonymous — leave Authorization blank

### `AssertStatus`

AssertStatus checks the response code; on mismatch it prints the body for debugging.

### `RequireStatus`

RequireStatus is like AssertStatus but fails the test immediately.

### `ParseJSON`

ParseJSON unmarshals into a map.

### `ParseJSONInto`

ParseJSONInto unmarshals into a typed destination.

### `authenticate`

- `if os.Getenv("TEST_PREVIEW_LOGIN") == "" {`: Preview auth (PREVIEW_AUTH_MODE=local) mints a session without an IdP; it is how the boundary CI job and the local stack get a credential. Tried only when nothing explicit was given, and only when the caller opted in, so a suite pointed at a real deployment never quietly authenticates as somebody.

### `previewLogin`

previewLogin obtains a session token from the stack's preview-auth endpoint. Only reachable when auth runs with PREVIEW_AUTH_MODE=local; anything else answers 404 and this returns an error rather than a token.

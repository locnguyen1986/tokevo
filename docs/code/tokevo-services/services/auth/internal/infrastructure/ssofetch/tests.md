# tokevo-services/services/auth/internal/infrastructure/ssofetch: tests

## fetch_test.go

### `TestCheckURL`

- `"http://example.com/md",`: public but not https
- `"ftp://keycloak/md",`: allowed host, wrong scheme

### `TestFetchRefusesLoopbackAndItsRedirects`

- `g := NewGuard("127.0.0.1")`: An allowed host may be fetched over http on a private address...
- `redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {`: ...but its redirect to a host that is not allowed is refused.

### `TestDialExemptionFollowsTheDialedHost`

The private-host exemption belongs to the host being dialed, not to the URL a fetch started from: a redirect hop is dialed under its own host's rules.

- `if _, err := g.dialContext(ctx, "tcp", net.JoinHostPort("localhost", port)); !errors.Is(err, ErrBlocked) {`: localhost resolves to the same private address but was not allowed.

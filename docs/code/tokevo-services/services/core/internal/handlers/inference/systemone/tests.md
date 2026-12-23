# tokevo-services/services/core/internal/handlers/inference/systemone: tests

## handler_test.go

### `fakeResolver.err`

- `err      error`: returned for every lookup when set

### `TestEvaluate_BareJevIdIsResolvedUnderTheCatalogPrefix`

- `if res.inactive[0] || res.inactive[1] {`: An inactive model is off for API-key callers too.
- `` if string(fwd.got.Body) != `{"state":"x","model":"jev-latest","questions":{}}` { ``: The body already carried the provider's id, so it goes out untouched.

### `TestEvaluate_ResolverFailureIs5xxAndNotFoundStays404`

Only an unknown model is a 404; a resolver failure is a 5xx.

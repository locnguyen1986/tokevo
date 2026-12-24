# tokevo-services/services/core/internal/infra/mediafetch

## fetcher.go

### `Fetcher.Fetch`

- `if errors.Is(err, errDestinationBlocked) {`: net/http wraps dial errors in url.Error/net.OpError. Preserve the security refusal's classification before discarding the raw URL/cause.

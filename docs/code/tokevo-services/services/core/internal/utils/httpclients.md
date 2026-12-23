# tokevo-services/services/core/internal/utils/httpclients

## resty.go

### `NewClient`

- `client := resty.New().SetTimeout(30 * time.Second).SetTransport(http.DefaultTransport)`: Route resty through the process default transport. When OTEL_ENABLED is on, runtime.startTracerProvider has replaced http.DefaultTransport with an otelhttp-wrapped one, so resty calls get client spans + traceparent injection too (resty builds its own transport otherwise, which would bypass the global wrap).
- `client.SetRedirectPolicy(resty.RedirectNoPolicy())`: Provider credentials must stay at the selected endpoint. Keep the original response available to callers without replaying the request at Location.

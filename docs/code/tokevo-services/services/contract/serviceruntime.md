# tokevo-services/services/contract/serviceruntime

## env.go

### `ListenAddr`

ListenAddr is the address a service listens on for a port. HTTP_HOST empty (the default) means every interface, which containers need; Tokevo Lite sets 127.0.0.1 so its internal services are never reachable from outside.

## observability.go

### `metricsRegistryOnce`

metricsRegistry is the process's ONE Prometheus registry.

It is package-level rather than created inside StartMetricsListener so a service can register its own collectors without having to do it before the listener starts. Registration order used to be load-bearing — a collector registered after the listener was built went to a registry nobody scraped, and the symptom was a metric that simply never appeared. A single lazily created registry removes the ordering constraint entirely.

### `MetricsRegistry`

MetricsRegistry returns the registry the /metrics listener serves.

### `RegisterMetrics`

RegisterMetrics adds service-owned collectors to the scraped registry.

It tolerates a duplicate registration rather than panicking, because the alternative makes a test that builds two service instances in one process crash on the second — and "the metric was already registered" is never a reason to fail a request path.

## proxy.go

### `ProxyOptions.ModifyResponse`

ModifyResponse, when non-nil, runs on every response before it is written back to the caller. Use it for header normalization that only the gateway should own — e.g. dropping upstream CORS headers so the gateway's own CORS middleware is the single source of truth (preventing duplicate Access-Control-Allow-Origin headers when the upstream proxies further into a service that emits its own CORS, such as a compat fall-through to Core).

### `ProxyOptions.ErrorHandler`

ErrorHandler, when non-nil, replaces the default flat 502 for transport-stage failures. A caller that installs its own limits on the request (a body ceiling, a circuit breaker) is the only party that can translate the resulting error into the status the client should see; the default handler cannot tell "the upstream is down" from "this body outgrew its limit" and answers 502 to both.

### `ProxyOptions.Transport`

Transport, when non-nil, replaces the default pooled transport. A caller that owns retry, circuit-breaking or per-class timeout policy supplies it here so every proxy it builds is governed the same way, rather than one hand-built proxy having those controls and the rest silently running on the generic defaults.

## router.go

### `NewRouter`

- `router.Use(otelgin.Middleware(serviceName))`: Inbound server span per request. Runs AFTER traceContextMiddleware so the span is a child of the extracted remote trace, and BEFORE the handlers so any otelhttp client span on an outbound hop nests under it. No-op (non-recording) when OTEL_ENABLED is off / no exporter is installed; covers every current and future route with zero per-route wiring.

### `MountOpenAPI`

MountOpenAPI serves the swag-generated swagger.json at /openapi.json and /swagger.json without auth so docs tools, the gateway aggregator, and CI generators can fetch it directly. specPath is the on-disk path to the file produced by `swag init` (typically `./swagger/swagger.json` relative to the service's working directory).

Mount before any auth middleware so the spec stays reachable for unauthenticated consumers.

## tracing.go

### `StartTracing`

StartTracing wires a real OTLP/HTTP span exporter + batching TracerProvider when OTEL_ENABLED is truthy, and installs it as the global provider so the otelhttp instrumentation already in place actually EXPORTS spans.

Without this, InitOTel only installs the W3C propagator and the global TracerProvider stays a no-op — spans propagate across hops (traceparent flows gateway → core) but are never exported anywhere. Call AFTER InitOTel so the propagator is already set.

Connection settings come from the standard OTEL_EXPORTER_OTLP_\* env vars (read directly by otlptracehttp.New), e.g.

```text
OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector:4318
OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer%20...   (optional)
```

Sampling honors OTEL_TRACES_SAMPLER_ARG (ratio 0..1, default 1.0).

Returns a shutdown func that flushes the batch processor and closes the exporter. Safe to `defer` unconditionally: it is a no-op when tracing is disabled or exporter init failed (failure degrades, never blocks boot).

- `http.DefaultTransport = otelhttp.NewTransport(http.DefaultTransport)`: Master switch for outbound HTTP spans: wrap the process-wide default transport once. Every http.Client with a nil Transport (the vast majority here — they only set Timeout) routes through it, so bespoke clients get client spans + traceparent injection with zero per-call edits. Clients that set their OWN Transport (resty, aws-sdk) are instrumented at their construction site instead.
- `res, err := resource.Merge(`: Empty schema URL on the custom attributes so resource.Merge never conflicts with resource.Default()'s schema (which tracks whatever semconv version the SDK ships). Literal attribute keys keep this stable across otel/semconv version bumps.

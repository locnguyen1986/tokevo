# tokevo-services/services/core/internal/handlers/insights/otlpingest

## handler.go

### `Handler.handle`

- `h.logger.Warn().Str("signal", signal).Str("client", middlewares.OTLPClientLabel(c)).Msg("telemetry export f...`: Logged with the client so the rejection rate can be split by exporter (Claude Code and Cowork share one OTel SDK User-Agent).
- `result, err := clienttelemetry.ParseExport(signal, body, binary, clienttelemetry.ExportContext{`: The launch id header is the join key the launcher put on BOTH this export and the agent's inference requests (usagemeta.LaunchHeader).

## route.go

### `OTLPIngestRoute`

OTLPIngestRoute handles OTLP telemetry ingestion routes.

### `NewOTLPIngestRoute`

NewOTLPIngestRoute creates a new OTLPIngestRoute.

### `OTLPIngestRoute.RegisterPublicRouter`

RegisterPublicRouter mounts /v1/metrics/:taskId/v1/logs and /v1/telemetry/users/:userId/v1/logs.

AuthzOTLPAPIKey checks the API key at the gateway, puts the validated principal id in the context and strips X-API-Key and Authorization; the handler reads only that id.

- `reg.Register(http.MethodPost, "/metrics/:taskId/v1/metrics", policy, r.handler.HandleMetrics, otlpAuth)`: All signals use the same authenticated, nonbilling ingestion boundary.

# tokevo-services/tests/e2e/usage: tests

## usage_test.go

Package usage_test is the end-to-end suite for the analytics/usage pipeline: it fires real inference through the gateway (and one OTLP export, which must not become a usage row) with an API key and asserts the rows surface — attributed to that key — on the usage API v2 (/v1/usage/me/requests, /v1/generation, /v1/usage/me/activity, /v1/usage/me/keys, /v1/usage/me/keys/:id).

Requirements (skipped otherwise):

- TEST_API_KEY: an sk_\* key of the target stack (key attribution is the point of the suite, so a JWT is not a substitute).
- TEST_USAGE_MODEL: a model served by a registered provider (default "tokevo-1-preview").
- TEST_USAGE_FAIL_MODEL (optional): a model routed to an upstream that always fails (tests/cmd/usagestub serves "usagestub-error") — enables the failure-row test.

Capture is asynchronous (bounded batch writer, every 500 ms default 500), so every assertion polls.

### `generation`

generation mirrors the caller-facing fields this suite asserts on.

### `fireChat`

fireChat sends one chat completion and returns the raw response.

- `body["stream_options"] = map[string]any{"include_usage": true}`: Ask for the final usage chunk (OpenAI stream contract); providers that ignore stream_options simply stream without usage.

### `waitForGeneration`

waitForGeneration polls /v1/usage/me/requests with the given query until a row matching accept appears, and returns it.

### `TestChatCompletionRecordsUsageWithKeyAttribution`

TestChatCompletionRecordsUsageWithKeyAttribution fires a non-streaming chat completion authenticated by API key and proves the row lands with tokens, request-grade dimensions, and — the A5 claim — the key id, then reads the same row back via /v1/generation.

- `genResp, genBody := testclient.Get(t, "/v1/generation?id="+*row.ExecutionID)`: /v1/generation is keyed by the execution id (the id the inference response carries in X-Tokevo-Execution-Id), not the request id.

### `TestStreamingChatRecordsTTFT`

TestStreamingChatRecordsTTFT proves a streamed completion records stream=true with a time-to-first-token measurement.

### `TestUpstreamFailureRecordsErrorRow`

TestUpstreamFailureRecordsErrorRow proves a failing upstream still writes an analytics row carrying the error class (pre-A2, errored requests left no row at all). Needs TEST_USAGE_FAIL_MODEL routed to an always-failing upstream (tests/cmd/usagestub's "usagestub-error").

- `resp, _ := fireChat(t, failModel, false)`: An upstream failure is forwarded as-is (status and body mirrored), so the caller sees the upstream's 5xx; the analytics row is where the attribution lives — that is the point.

### `TestActivityKeysAndDetailReflectTraffic`

TestActivityKeysAndDetailReflectTraffic fires one completion and walks the aggregate surfaces: per-key summaries, the key-filtered hour-granularity activity series, and the single-key drilldown.

- `deadline := time.Now().Add(pollTimeout)`: Per-key summaries include this key with real traffic.
- `aResp, aBody := testclient.Get(t,`: Hour-granularity activity filtered to this key has today's bucket.
- `dResp, dBody := testclient.Get(t,`: The single-key drilldown agrees.

### `TestOTLPIngestAcknowledgesWithoutUsageRow`

TestOTLPIngestAcknowledgesWithoutUsageRow posts a claude_code.api_request OTLP log record authenticated by X-API-Key. The OTLP importer feeds the client-telemetry store, never token_usage: legacy source=otlp usage events are rejected (docs/reference/client-telemetry.md), so the export is acknowledged with 200 and must NOT surface as a usage row. Every OTLP failure path answers 200 {} by design, so the row check runs against the usage API, never the ingest response.

- `model := "e2e-otlp-" + strings.ToLower(strings.Trim(testclient.TestRunID, "_"))`: A unique lowercase model name is the correlation handle.
- `req.Header.Set("X-API-Key", testclient.AccessToken)`: X-API-Key is the OTEL_EXPORTER_OTLP_HEADERS canonical channel.
- `time.Sleep(3 * time.Second)`: Capture is asynchronous; give a (wrongly) written row time to surface.

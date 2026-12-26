# tokevo-services/services/core/internal/infra/insightsummarizer

## catalog.go

### `ModelResolver`

ModelResolver picks the provider row that serves a catalog model id — the same selection /v1/chat/completions makes (active provider models, live providers, routing cost). handlers/catalog/models.ProviderHandler is the one production implementation.

### `OrganizationModels`

OrganizationModels answers the internal model a platform administrator chose for an organization in the console ("" when none). The organization service is the one production implementation.

### `Forwarder`

Forwarder is the one upstream call, the same one every /v1 dialect handler makes: it selects the endpoint, applies the credential in the provider's scheme, reserves capacity, parks a 429 and rotates credentials through RetryCredential. inference.InferenceProvider is the production implementation; the generator never builds an upstream client of its own.

### `PoolSession`

PoolSession is one request's walk through the Claude Pool credential order: the surface of \*claudepool.Session the generator drives, exactly as the /v1/messages handler does.

### `PoolSessions`

PoolSessions opens a PoolSession for a native Anthropic provider, or nil when the pool does not apply — off, not an anthropic provider, endpoint not on the allowlist, organization not opted in, or a request shape a pooled subscription token would reject. nil is the provider-key path.

### `ClaudePoolSessions`

ClaudePoolSessions adapts the Claude Pool service. A nil service is a pool that never applies.

### `summaryMaxTokens`

summaryMaxTokens bounds one answer. A session summary carries one line per prompt, so a long session needs room: at 1500 a 60-prompt session was cut mid-JSON and failed to parse on every sweep.

### `maxAnswerBytes`

maxAnswerBytes bounds how much of an upstream answer is kept; a summary is a few kilobytes of JSON.

### `Routed`

Routed is the Generator Insights runs in production. For each organization it answers with, in order:

1. the organization's internal model (organizations.internal_model), called through the catalog → provider routing on the provider's credential;
2. the legacy external endpoint, when TOKEVO_INSIGHTS_SUMMARY_BASE_URL, _API_KEY and _MODEL are all set — unchanged from before organizations could choose;
3. TOKEVO_INSIGHTS_SUMMARY_MODEL alone, as a deployment-wide default routed like (1);

and insightsummary.ErrNoModel when none applies, so that organization is left unsummarised until an administrator picks a model for it.

A routed call is the same forward the public routes make. The provider's kind picks the wire shape (dialect.go): Anthropic Messages for `anthropic` providers, whose native route may serve from the organization's Claude Pool — the session is opened with this request's real shape, so the pool applies exactly when it would for a caller posting the same body to /v1/messages — and OpenAI chat completions for everything else, which is how the Jan Router serves Claude, GPT/Codex and Gemini models alike.

### `NewRouted`

NewRouted wires the production generator. pool and external may be nil; defaultModel may be empty.

### `Routed.RequiresOrganizationModel`

RequiresOrganizationModel is true when nothing deployment-wide can answer, so only organizations with a chosen model are worth sweeping.

### `Routed.Available`

Available reports whether Complete has something to call for the organization. A deployment-wide fallback answers without a lookup; only a deployment with none reads the organization's choice.

### `Routed.Complete`

Complete runs one exchange for the organization and returns the text and the catalog id of the model that answered.

### `Routed.routed`

- `upstream := strings.TrimSpace(providerModel.ProviderOriginalModelID)`: The provider's own id goes upstream, exactly as the chat handler's body rewrite does; the catalog id is what the summary is stamped with.
- `var sess PoolSession`: Native Anthropic providers may serve from the organization's Claude Pool. The session is opened with this request's real shape (its first system block is the summary instruction), so the pool takes part exactly when it would for a caller posting the same body; nil is the provider key.
- `observedFinal := false`: Every upstream answer is observed exactly once, the /v1/messages rule: a rejection the pool rotates past is observed in RetryCredential; one it declines to rotate past is the final answer and is observed there too, so the post-forward observation below must skip it.

### `Routed.forward`

forward runs the shared passthrough into memory and bounds how long the summariser waits for it. The forward's upstream context is detached from the caller's (it outlives a disconnected client so usage can be scraped), so the bound has to be enforced here: past it the answer is abandoned — the forward finishes on its own, bounded by the inference stream timeout, and the captures stay for a later sweep.

### `providerEndpointURLs`

providerEndpointURLs lists EVERY URL the provider row could route to — the endpoints list and base_url — because the forward falls back to base_url when the endpoint list is unhealthy, and the pool releases a secret only when all of them pass its host allowlist. Mirrors handlers/inference/messages.

### `errBusy`

The provider answered 429, or Tokevo's own limit for the provider key did. `Routed.Try` asks again until its caller's time is over, because a relay's limit on requests at the same time must not rule out the cheapest writer.

### `Routed.Try`

Asks a model for one word on the same path a summary takes, so a model that passes can write summaries.

## dialect.go

### `dialect`

dialect is the wire shape a provider speaks. Two are enough for the routed catalog today: OpenAI chat completions for OpenAI-compatible providers (custom, jan, openai, openrouter, … — this is also how the Model Router serves Claude, GPT/Codex and Gemini models), and Anthropic Messages for providers of kind `anthropic`, whose native route (and Claude Pool) only understands that shape. The Responses API is not spoken: no catalog provider needs it for a one-shot, non-streaming text answer.

### `anthropicRequest`

Anthropic Messages shapes — only the fields a one-shot text answer needs.

### `parseAnthropicResponse`

parseAnthropicResponse reads a Messages API body and returns the joined text blocks, turning the error envelope or an empty answer into an error.

## openai.go

Package insightsummarizer is the one model call Insights summaries make: a non-streaming chat completion. Routed (catalog.go) is the production Generator: it calls the internal model a platform administrator chose for the organization in the console, through core's own catalog → provider routing and the same upstream forward as the public routes, speaking the provider's dialect (dialect.go: Anthropic Messages for `anthropic` providers, OpenAI chat completions otherwise). Client (this file) is the legacy external-endpoint path, kept for deployments that set TOKEVO_INSIGHTS_SUMMARY_{BASE_URL,API_KEY,MODEL} to point the summaries of organizations without a chosen model at a separate OpenAI-compatible service.

### `New`

New returns nil when the configuration is incomplete: a missing base URL, key or model means "summaries off", never a half-configured client.

### `Client.Complete`

Complete sends one system + user exchange and returns the assistant text.

### `newChatRequest`

newChatRequest is the one request shape both generators send: low temperature, bounded output, never streamed.

### `parseChatResponse`

parseChatResponse reads an OpenAI-compatible chat completion body and returns the assistant text, turning an error status or an empty answer into an error the caller can log.

### `plain`

Some models refuse a temperature or `max_tokens`. After a 400 that names one of them the request is sent once more without it, with `max_completion_tokens`.

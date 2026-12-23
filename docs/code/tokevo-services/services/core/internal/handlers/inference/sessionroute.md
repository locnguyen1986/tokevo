# tokevo-services/services/core/internal/handlers/inference/sessionroute

## sessionroute.go

Package sessionroute derives the routing-only session key for one request and feeds the repeat-prompt counter.

The raw session id is read ONCE per request, in this order:

1. the body session: the session_id in Claude Code's metadata.user_id (or a declared metadata session), else prompt_cache_key (Codex, omp);
2. the session headers: the usagemeta spellings, Codex's session-id among them, then X-Claude-Code-Session-Id;
3. X-Tokevo-Launch-Id, as a routing fallback only. The forward strips it upstream (infra/inference tokevoClientHeaders); it is read here, from the inbound request, before that happens.

Only routing reads the result: endpoint hashing, Claude Pool affinity and tokevo_inference_repeat_prompt_total, and each sees only a key hashed with the server secret (domain/routing/sessionrouting). Usage attribution does not move to it: the usage row's client_session_id is still usagemeta's, and a launch id never becomes one.

the repeat-prompt counter

### `PromptIDHeader`

PromptIDHeader is Claude Code's per-turn hint header, shared by the main turn and its subagent calls. When present it is the repeat counter's prompt id.

### `maxPromptIDLength`

maxPromptIDLength bounds the header value hashed into the repeat key.

### `Raw`

Raw is the request's raw routing session id, "" when it carries none. It is derived once and memoized on the context. Never log it, never label a metric with it: hash it first (EndpointKey, AffinityKey).

### `OrgID`

OrgID is the organization the keys are scoped to: the authenticated principal's, never a header. 0 when the request carries none.

### `EndpointKey`

EndpointKey is HMAC(secret, org ‖ session) for this request, the key the forward's endpoint choice hashes. Zero when the request has no session.

### `AffinityKey`

AffinityKey is HMAC(secret, org ‖ user ‖ model ‖ session) for this request, the Claude Pool's credential-affinity key.

### `repeatPaths`

repeatPaths are the dialects whose bodies carry a conversation.

### `RepeatMiddleware`

RepeatMiddleware counts tokevo_inference_repeat_prompt_total: a generation whose session key and prompt id were seen on this replica within sessionrouting.RepeatWindow. It runs before traffic-guard, so a client resending a turn that traffic-guard refused is counted too. It never changes the request. A request with no session, or no prompt id (no hint header and no user message), is not counted.

### `ObserveRepeat`

ObserveRepeat checks one request against d and counts a repeat. Exported for tests, which pass their own detector.

### `ClientLabel`

ClientLabel folds the request's client onto the counter's allow-list: claude, codex, omp, other. The declared X-Client-Name first, then the User-Agent's product token, as usage metadata does.

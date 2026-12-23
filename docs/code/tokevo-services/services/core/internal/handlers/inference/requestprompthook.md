# tokevo-services/services/core/internal/handlers/inference/requestprompthook

## hook.go

Package requestprompthook is the request-path glue of request prompt staging (domain/insights/requestprompt): it reads the service off the gin context, decides per request, and hands the turns to the service's non-blocking writer. It never blocks, never fails a request, and does nothing when the organization has prompt summaries off.

### `Middleware`

Middleware puts the service on every request's context so the inference path can find it without carrying the dependency.

### `Observe`

Observe stages the prompts of a request that continues a conversation the client named no session for (usagemeta.ConversationFor), under the organization and owner its usage row is written for. body is the bytes the forward sends, so a guardrail mask or cloak applies to what is kept.

Only a person's own key qualifies: an assigned agent key, or any principal that is not an API key, stages nothing, so product traffic served on behalf of others is never summarised as a member's work.

- `conv = usagemeta.ConversationFromBody(body)`: The protected body is what may be kept; its turns sit at the same positions, and its opening turn still anchors the session derived from the caller's bytes.
- `svc.Stage(captures)`: The opening turn rides on every request; Stage skips event ids this replica already wrote, so it costs no write slot after the first.

# tokevo-services/services/core/internal/handlers/inference/usagemeta

## conversation.go

### `ConversationSessionPrefix`

ConversationSessionPrefix names the session id usagemeta derives for a request that carried no session id and no launch id. Agents resend their whole history on every turn, so the opening turn (system text and first user message) is the same on every request of one conversation and differs between conversations an agent runs side by side. The derived id stands in for the session id the client did not send; it is a label like every other session id here, never authorization, routing or pricing.

### `conversationKeyHexLength`

conversationKeyHexLength keeps the derived id well under MaxClientSessionIDLength while leaving 128 bits of the keyed digest.

### `MaxPromptLength`

MaxPromptLength bounds a request prompt kept for summaries, the same bound the telemetry capture applies (client_prompt_captures CHECK).

### `Turn`

Turn is one user message of a conversation: its position in the request's message list and its text.

### `Conversation`

Conversation is what one request body says about the conversation it belongs to.

### `Conversation.Digest`

Digest is SHA-256 over the opening turn's text; nil when the body has no user text to anchor on.

### `Conversation.MultiTurn`

MultiTurn reports that the body continues past its first user message, i.e. this is not the conversation's opening request. A one-shot call is never given a derived session: it would make every independent request a session of its own.

### `Conversation.First`

First is the conversation's first user message.

### `Conversation.Latest`

Latest is the newest message when it is a person's turn: a user message with text and no tool result. Nil when the newest message is a tool result, an assistant turn or anything else an agent loop produces.

### `ConversationFromBody`

ConversationFromBody reads the opening and newest turns of an Anthropic Messages, OpenAI Chat or OpenAI Responses body without decoding it into a request type. A body that is not a JSON object yields the zero value.

### `conversationItems`

- `return []conversationItem{{Role: "user", Content: value}}`: Responses accepts a bare string as the whole input: one user turn.

### `conversationOf`

- `instructions := []string{}`: Chat (and Responses item lists) carry the system prompt as leading system/developer messages rather than a top-level key; they belong to the opening turn as much as Anthropic's `system` does.

### `textOf`

textOf is the text of a content value: a string as is, or the text parts of a content array (Anthropic text blocks, Chat text parts, Responses input_text) joined by newlines. Images, cache markers and tool blocks are not text and are skipped, so a cache breakpoint moving between turns does not change the result.

### `hasToolResult`

hasToolResult reports an Anthropic content array carrying a tool_result block: the user message an agent loop sends back, not a person's turn.

### `clipPrompt`

clipPrompt drops NUL characters, which a PostgreSQL text column refuses (a JSON "\u0000" in a message decodes to one), and truncates at a rune boundary: the summariser wants the ask, not the paste.

### `conversationMemoKey`

conversationMemoKey memoizes ConversationFor per request.

### `ConversationFor`

ConversationFor is the conversation of a request that named no session of its own: no session id in its headers or body, no launch id, and a client label this deployment recognises (an unlabelled SDK or script is usage, not a session, as in the reconciler). sessionID is the derived ConversationSessionPrefix id, "" when the request is the opening one-shot turn or does not qualify. Read at most once per request.

### `clientNameOf`

clientNameOf is the client label Collect stamps: the declared X-Client-Name, else the User-Agent's product token, reconciled for clients that share a config file. Nil when neither names anything.

## usagemeta.go

Package usagemeta collects the request-scoped analytics dimensions every usage event shares — caller identification headers, the request id, and the authenticated API key — so the four inference write paths (chat, messages, responses, passthrough) stamp identical metadata instead of re-implementing the extraction. Web-layer glue by design: it reads gin state so the domain packages don't have to (R1).

### `Meta`

Meta is the per-request analytics envelope.

### `Meta.WorkloadClass`

WorkloadClass is X-Tokevo-Workload-Class after NormalizeWorkloadClass; nil when the header was absent or did not pass the shape check.

### `Meta.AgentType`

AgentType / AgentID / AgentRevision are the authenticated key's manual agent classification as admitted for THIS request (delegation claims tokevo.principal.agent_\*). Nil when the key is unassigned or the caller did not authenticate with a key. Stamped on every write path so an owner's later reassignment changes future rows only.

### `Meta.LaunchID`

LaunchID is X-Tokevo-Launch-Id: the id `tokevo launch` minted for the agent process and also put on its OTLP exports. ClientSessionID is the session id the agent attached to the request itself (Forward sets it from the body; headers and the raw body are the fallbacks). When the request carried neither, ClientSessionID is the ConversationSessionPrefix id derived from the conversation the body continues (ConversationFor). Both are what Insights joins client telemetry to this row by, and both are labels: bounded, shape-checked, never authorization.

### `Meta.Tags`

Tags are the caller's X-Tokevo-Tag labels after NormalizeTags: sorted, de-duplicated, at most MaxTags. TagsRejected counts the values dropped for shape or count so a capture record can say a tag never landed. Labels only — never authorization, routing or pricing (docs/reference/tags.md).

### `Collect`

Collect extracts the envelope from the request context. Empty values stay nil so the columns read NULL rather than "".

- `if agent := middlewares.AgentAttributionFromContext(c); agent != nil && agent.ID != "" && agent.Type != "" ...`: The token_usage shape CHECK wants the identity, its type and a positive revision together or all absent, and the batch writer sends a whole batch in one statement — so the triple is stamped together or not at all here, without relying on the ingress that always supplies all three. agent_revision is a 32-bit column while the claim is int64 (it counts owner edits of one key, so the range is unreachable); a value beyond it drops the whole triple rather than wrapping.
- `m.ClientName = clientNameOf(c)`: The declared label first; the User-Agent's product token when the caller sent none or one this deployment does not know. Several clients reach us without the header — OpenCode and Pi keep it in a provider file they do not forward, and DeepSeek Harness configured by hand rather than through `tokevo launch` never has it — so their traffic arrived as "unknown" while the User-Agent named them. A label is never invented: an unrecognised agent stays unknown. Codex CLI and the Codex app share one config file, so one launcher's header can ride on the other client's requests; clientNameOf reconciles that.
- `m.ClientSessionID = &derived`: No session id and no launch id: the conversation the body continues stands in for the session the client did not name.

### `Meta.Apply`

Apply stamps the envelope onto a usage event. RequestID only fills a nil field: the responses path deliberately keys its rows by the response public id and must keep doing so.

### `WorkloadClassHeader`

WorkloadClassHeader is the request header a caller uses to say what kind of work a request was, so analytics can compare cost per outcome across classes of work and not only across models. The Tokenomics Foundation's Big-T framework will name the classes; until it does the vocabulary is open (see docs/reference/workload-class.md for the starter set).

### `maxWorkloadClassLen`

maxWorkloadClassLen matches the column's CHECK in the schema.

### `NormalizeWorkloadClass`

NormalizeWorkloadClass trims, lower-cases and shape-checks a header value. ok is false for an absent, empty, over-long or malformed value, and the caller writes NULL: a class that would have failed the column constraint is dropped here rather than failing the whole usage batch on the hot path.

### `TagHeader`

TagHeader is the request header a caller labels a request with, repeatable and comma-separated: `X-Tokevo-Tag: exp-42, task:pick-and-place`. TagHeaderAlias is the unprefixed spelling, accepted for one release.

### `MaxTags`

MaxTags bounds the labels one request carries; the rest are dropped.

### `maxTagLen`

maxTagLen matches the {0,63} bound in tagShape; the database does not enforce it.

### `NormalizeTag`

NormalizeTag trims, lower-cases and shape-checks one tag value.

### `NormalizeTags`

NormalizeTags splits every value on commas, normalises each part, removes duplicates and sorts. rejected counts non-empty parts that failed the shape check plus those beyond MaxTags. A malformed tag is dropped, never an error: a label must not fail an inference call.

### `MergeTags`

MergeTags unions tag sets under the same MaxTags bound, giving earlier sets priority: tags are taken set by set, in order and de-duplicated, until the bound is reached, and only then sorted. The caller passes the request's own tags first and organization defaults after, so a default can fill a free slot but never push out a request tag, however it sorts. Values are normalised as NormalizeTags does; malformed ones are dropped.

### `TagsFromHeaders`

TagsFromHeaders reads every X-Tokevo-Tag and Tokevo-Tag occurrence.

### `LaunchHeader`

LaunchHeader carries the launch id `tokevo launch` mints once per agent process and sends on every inference request AND every OTLP export.

### `ClientSessionKey`

ClientSessionKey is the gin context key a handler that has already parsed the request body sets (passthrough.Forward does) so Collect need not read the body a second time. The value is the session id found, or "" when the body was read and carried none — both mean "already parsed", so the raw body fallback below is skipped either way.

### `MaxLaunchIDLength`

MaxLaunchIDLength and MaxClientSessionIDLength bound the two labels; the session bound matches clienttelemetry.MaxSessionIDLength so the same id from both sides folds into one client_sessions row.

### `labelShape`

labelShape is the same alphabet the telemetry parser admits for a session id: an identifier, never free text.

### `Label`

Label trims a client-supplied identifier and admits it only when it is non-empty, within limit and identifier-shaped. Anything else is dropped, never truncated: a truncated id would join to nothing on the other side.

### `UpstreamRequestID`

UpstreamRequestID is the request id the CLIENT saw on the response: the upstream's own `request-id` / `x-request-id` when it sent one, else the gateway request id the forward added in its place. Claude Code records it as api_request.request_id; the reconciler joins on it first.

### `clientSessionHeaders`

clientSessionHeaders are the header spellings agents use for their own session identity (Codex sends session_id / conversation_id on Responses calls; OpenAI-style SDKs use the dashed forms). Both underscore and dash spellings are listed because net/http canonicalises them differently.

### `ClaudeCodeSessionHeader`

ClaudeCodeSessionHeader is Claude Code's own session header, stable across `--continue`. It is the LAST source clientSessionOf consults: after the body, after every header above, and after the raw-body fallback. Claude Code's session normally comes from the body (metadata.user_id), so the header only fills in for a body that carries none, and no request that any earlier source attributed changes. The id goes through Label like the others: over MaxClientSessionIDLength or of the wrong shape, it is dropped, never truncated.

### `ClientSession`

ClientSession is the session id the client attached to the request — the same label Collect stamps on the usage row — or "" when it sent none. The model router keys its per-session memory on it.

### `clientSessionOf`

- `bodyParsed := false`: bodyParsed distinguishes "a handler already walked the body" (key set, possibly to "") from "nobody has looked yet" (key absent): only the latter falls through to reading the raw body here.

### `bodySessionMemoKey`

bodySessionMemoKey memoizes BodySession. It is deliberately NOT ClientSessionKey: setting that key changes clientSessionOf's source order (body before headers), and only passthrough.Forward may decide that, as it always has. A request the routing session key read early keeps the usage attribution it had.

### `shapeSessionKey`

shapeSessionKey holds the body session a caller read in its own walk of the captured body (passthrough's single parse).

### `RememberBodySession`

RememberBodySession records ClientSessionFromBody's answer for the request's captured body, read by a caller that walked that body anyway, so BodySession does not decode it again. s must be exactly what ClientSessionFromBody(raw) returns.

### `BodySession`

BodySession is ClientSessionFromBody for this request's raw body, read at most once per request: the first caller parses it, later callers (the routing session key, then passthrough.Forward) read the answer back. raw must be the request's captured raw body.

### `HeaderSession`

HeaderSession is the first session id the request's headers carry: the clientSessionHeaders spellings, then Claude Code's X-Claude-Code-Session-Id. It is the header half of clientSessionOf, for the routing-only session key (handlers/inference/sessionroute), which reads the same sources in the same order minus the raw-body fallback it does itself.

### `claudeUserIDSession`

claudeUserIDSession reads the session id out of Claude Code's opaque metadata.user_id, which is either a JSON object with a session_id field or the older "user_\<hash>_account_\<uuid>_session_\<uuid>" string.

### `ClientSessionFromBody`

ClientSessionFromBody reads the session identity an agent attached to its request body, without decoding the body into anything:

- Anthropic Messages: metadata.user_id — Claude Code encodes its session id in it (see claudeUserIDSession);
- OpenAI Responses / Chat: prompt_cache_key (Codex sets it to its conversation id), then metadata.session_id / conversation_id / thread_id when a caller declares one.

The body is forwarded unchanged (passthrough) or decoded by the handler (transforming paths); this is a read for a label, never a mutation, and a body that is not a JSON object yields "".

### `SessionFromMetadata`

SessionFromMetadata is the session ClientSessionFromBody reads from a body's `metadata` value. Exported for passthrough's single-walk parse, which must read it exactly as ClientSessionFromBody does.

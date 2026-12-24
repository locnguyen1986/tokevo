# Guardrails

An organization can screen its own inference traffic with **content policies**.
A policy holds rules that find secrets, personal data and denylisted content in
what a caller sends (and what the model answers), and **flag**, **mask**,
**cloak** or **block** it. Detection is deterministic and in-process: regular
expressions with checksum and context validation, the vendored
[gitleaks](https://github.com/gitleaks/gitleaks) secret rules and a small
prompt-injection heuristic set. Nothing leaves core to classify a request.

Guardrail events are **never billing evidence** and **never authorization**:
cost stays on `token_usage`, and no header or request tag (`X-Tokevo-Tag`)
can select, skip or weaken a policy.

Code: `services/core/internal/domain/content/guardrail` (engine, policies, service),
`handlers/inference/guardrailhook` (request path), `handlers/content/guardrailadmin` (HTTP),
`infra/database/repository/content/guardrailrepo`, `infra/inference/passthrough.go`
(`PassthroughRequest.Output`). The guardrail tables are in the core schema.

## Switching it on

| Who | Where | What |
|---|---|---|
| Platform admin (`admin.workspace.manage`) | Console → Organizations → *org* → Features | The `guardrails` feature (off by default). Off: requests are forwarded unchanged and stored policies are kept but not applied. |
| Platform admin | Console → Platform → Guardrails | Platform-wide enforcement: `enforce` · `flag_only` (every block, mask and cloak becomes a flag — an incident lever) · `off` (no screening). Counts per organization, never rules or matched content. |
| Organization admin (`org.admin`) | Web → Organization → Settings → Guardrails | Policies, the org default, a policy per API key, the sandbox, matches, settings. |

Policy, binding and settings changes reach every replica within 30 s
(`PolicyTTL`); the replica that took the write drops its cache immediately.
Every write is in the admin audit log.

## Which policy applies

```
platform enforcement off, or feature off           → nothing (byte-identical forward)
key bound to a policy  → that policy; if it is disabled → NOTHING (never falls back)
else                   → the organization's enabled default policy
else                   → nothing
```

A session (JWT) has no key and gets the default. The organization is the key's
bound organization, never a header.

## Rules and actions

| Type | Detects | Actions |
|---|---|---|
| `secrets` | the gitleaks v8.30.1 rules that read content (path-only rules are skipped) plus `password-in-url` and `tokevo-api-key` (built from the deployment's `API_KEY_PREFIX`): 223 in all | flag · mask · block (never cloak) |
| `pii` | `email`, `phone` (+country code), `us_phone`, `sg_phone` (+65, or a context word for 8 local digits), `credit_card` (Luhn + IIN), `iban` (mod-97 + length), `us_ssn` (issuance ranges), `us_itin` (9XX + group ranges), `us_aba_routing` (3-7-1 checksum + context word), `uk_nino` (HMRC prefix/suffix rules, upper case), `uk_nhs` (mod-11 + context word), `es_nif` (DNI/NIE mod-23 letter), `fr_insee` (NIR 97 key; unspaced needs a context word; Corsican 2A/2B not matched), `it_fiscal_code` (check character, omocodia), `sg_nric` (NRIC/FIN check letter, including the M series), `ip_address` (public only), `mac_address`, `crypto_wallet` (base58check), and up to 25 custom RE2 entities (optional Luhn) | flag · mask · cloak · block, per entity (`entity_actions`) |
| `keyword` | case-insensitive words, optional whole-word | flag · mask · block |
| `regex` | up to 100 RE2 patterns (no lookaround/backreferences; refused on save) | flag · mask · block |
| `max_chars` | total scanned characters over a limit | block |
| `prompt_injection` | instruction-override phrases, role-tag spoofing, hidden Unicode tags, zero-width runs — in tool output and the newest user turn only | flag · block |
| `tool_call` | tools a model asks for in its answer, by name and arguments: [tool calls](#tool-calls) | allow · flag · block |

- **mask** replaces the match with a tag (`[EMAIL]`, `[AWS_ACCESS_TOKEN]`, or `mask_with`).
- **cloak** replaces it with a format-valid stand-in (`u…@example.com`,
  `+1 555-01NN`, a Luhn-valid card of the same network, an IBAN with valid
  check digits, a documentation IP) derived from
  `HMAC(TOKEVO_GUARDRAILS_CLOAK_SECRET, org, key version)`. The same value
  always gets the same stand-in, so nothing is stored and prompt caching keeps
  working. The answer has the real values restored — in text **and** in
  tool-call arguments. Collisions fall back to mask. Without the secret, cloak
  rules mask.
- **block** refuses the request. `block_scope: latest_turn` only blocks a match
  in the newest message (older matches are flagged) — a usability trade-off for
  long agent sessions; the default `whole_request` blocks anywhere.
- Overlapping matches: the whole stretch they cover is replaced once. Mask wins
  over cloak, then the longer match.
- A number is also found beside other numbers (a card before its expiry date, an
  address before a port). A card inside a longer row of numbers must be written
  the way its network prints it, and a local Singapore number there must be
  written without a space. An email address inside a URL is not reported.
- Scores follow Presidio's model (context words add 0.35); `threshold`
  defaults to 0.5, so a bare 9- or 12-digit run needs a context word.
  The service reads 0 as "not set"; the editor accepts 0.05 to 1.

## Tool calls

A `tool_call` rule reads the calls a model makes in its answer (`toolcall.go`,
[ADR-0018](../../../docs/adr/0018-tool-call-rules.md)). It never runs or changes one.

```json
{"id": "no-force-push", "type": "tool_call", "action": "block", "enabled": true,
 "tools": ["Bash", "mcp__github__*"], "arguments": [{"name": "command", "pattern": "push .*--force"}]}
```

- **`tools`** (1 to 100): names, any case, where `*` is any text and `?` one character. A tool of an MCP server the provider calls
  is `mcp__<server>__<tool>`. A built-in Responses tool is its item type without `_call`, such as `local_shell`.
- **`arguments`** (up to 10, all must match): an RE2 pattern searched for in the argument `name`, or in any argument when there is no
  name. Values inside objects and lists count, and a list of words is also read as one line. Arguments that are not a JSON object are
  read as one text.
- **Order:** `flag` records and goes on; the first `allow` or `block` that matches decides. No decision means allowed.
- **`allow`** is strict: each pattern names its argument, every value of it must match, and unreadable arguments never do. Anchor the
  pattern (`^git status$`), because `git status; rm -rf /` also contains `git status`.
- **`block`** ends the answer like any output block (below). `stage` is always `output`.
- The event holds the tool's name as `entity`. With **Log matched content**, its sample is what the first pattern matched. An
  allowed call is not recorded.
- The sandbox takes `format: "tool_call"` and `{"name": …, "arguments": …}`.
- The `agent_firewall` preset flags destructive commands and credential files in any tool.

This checks what a model asks for; it is not a sandbox. A tool the provider runs itself has already run when its call arrives.

## What is scanned

Every string under `messages`, `system`, `input`, `instructions` and `prompt`,
in every turn and role (tool results, `function_call_output`, Anthropic
`system` and `tool_result` included), except identifiers and opaque payloads
(`model`, `id`, `name`, `signature`, `data`, URLs, …). `thinking`,
`redacted_thinking`, `reasoning`, media blocks and base64 data URLs are never
scanned or rewritten. A rewrite replaces whole JSON string tokens; every other byte
(key order, whitespace, unknown fields) is forwarded unchanged. The scan budget
(`max_scan_bytes`, newest content first) is 4 MiB by default; past it the
request is forwarded and marked `scan_truncated`, or blocked
(`on_truncate: block`).

A JSON body nested more than 512 levels deep cannot be screened. It follows the
fail mode below; when it is forwarded, `X-Tokevo-Guardrail` is `flagged` and an
`unscreenable_body` event is recorded.

## Voice

Audio cannot be screened: a Realtime session or WebRTC call streams it to the
provider as it is spoken (a call does not pass through Tokevo at all), and a
file transcription forwards the recording as uploaded. So for a key a policy
applies to, `/v1/realtime` (WebSocket and calls) and `/v1/audio/transcriptions`
answer **403 `guardrail_policy_unsupported`** unless the policy has
**`allow_unscreened_voice`** on (`guardrail_policies.allow_unscreened_voice`;
versioned, so a revert restores it). On, they are served
unscreened: no match, mask or event for the audio; a transcription's text
`prompt` is still screened. Off is the default, and a `PUT` that omits the
field turns it off. `/v1/audio/speech` sends text, and its `input` and
`instructions` are screened like any prompt either way. Under platform enforcement `flag_only`, which observes and
never refuses, voice is served whatever the policy says. Realtime refuses when
the policy cannot be resolved (503
`guardrail_unavailable`); a transcription follows the organization's fail mode
like any screened request.

## On the request path

`passthrough.Forward` screens the body once per request **before** the model
rewrite, capacity reservation and admission:

- **block** — `400` in the route's own dialect, never forwarded, nothing
  reserved, no `token_usage` row:
  ```json
  {"type":"error","error":{"type":"invalid_request_error","code":"guardrail_blocked",
   "message":"Request blocked by guardrail \"acme-default\" (rule \"pii\": credit_card in messages[0].content)."},
   "guardrail":{"policy":"acme-default","rule":"pii","entity":"credit_card","stage":"input"}}
  ```
  (OpenAI routes: `{"error":{"message","type","param":null,"code":"guardrail_blocked"},"guardrail":{…}}`).
  The message never contains the matched value.
- **mask / cloak** — the protected bytes are what the provider **and data
  capture** receive. This is the one documented body edit
  beyond the model id and stream usage, and only when the organization
  configured it.
- `/v1/messages/count_tokens` is screened too.
- Every screened response carries `X-Tokevo-Guardrail: none|flagged|masked|cloaked|blocked`
  and `X-Tokevo-Guardrail-Count`. They are set before the response starts, so
  on a stream they report the request stage only; an output mask or block shows
  in the stream itself.
- **Fail mode.** If the policy cannot be resolved (or loading or screening
  panics), or the body cannot be screened, the request is forwarded unscreened and counted — unless the
  organization chose `fail_mode: closed`, which answers `503
  guardrail_unavailable` (an outage, not a content refusal). A replica keeps
  serving the last policy it loaded while a reload fails (retrying every 5 s,
  not on every request), and remembers the fail
  mode across cache invalidation; an organization it has not loaded since it
  started, while the database is unreachable, is treated as open. Policy loads
  are shared between concurrent requests and run detached from the request
  that started them (5 s bound), so one caller going away fails no one else.

## On the way back

Only when the policy has output or tool-call rules, or the request was cloaked; otherwise the
answer stays byte-for-byte. The forward then asks the provider for an unencoded
answer (`Accept-Encoding: identity`); a provider that encodes anyway (gzip,
br, deflate) is decoded and the client gets the plain answer.

- **An answer that cannot be screened** — over 32 MiB, nested more than 512
  levels deep, or in an encoding core cannot decode — is relayed as is (logged) for an organization that fails
  open, and replaced by `503 guardrail_unavailable` for one that fails closed.

- **Non-streaming 2xx** answers are held (≤ 32 MiB), restored and masked, and
  sent with a corrected `Content-Length`; an output block becomes the dialect's
  refusal. A stream core had already started (early commit) that the provider
  answered with a whole body is screened the same way before it is re-sent as
  the dialect's stream; a block there ends it with the dialect's error event.
- **Streams** pass through an SSE rewriter for all three dialects. It masks what
  the same non-streaming answer would have masked, wherever the provider cuts
  the text:
  - Each text channel (a content block, or a field such as `content`, `refusal`
    or a provider's reasoning field) holds back 256 bytes, and is screened again
    after every 48 new bytes. An email address with a very long domain can hold
    320 bytes.
  - Text already sent stays available as context (1 KiB, more while a rule such
    as the `curl` one still needs it), so a value is recognized by the words
    before it.
  - A match that has begun and can still grow — a long token, a private key, a
    customer pattern such as `<a>.*</a>` — is held until it is decided, for at
    most 16 KiB (screened in steps of a sixteenth, so 17 KiB). Built-in rules
    anchored to a keyword look no further than 8 KiB. Beyond the limit, the held
    text counts as matched: it is masked (or the stream blocked), and the rest
    of it is left out until the pattern can no longer continue. A pattern
    that begins with `.*` can reach the limit on a very long line.
  - A flag rule changes nothing, so it holds nothing back. A flagged match longer
    than 16 KiB may not be recorded on a stream.
  - A tool call (Anthropic `*tool_use`, Chat `tool_calls` and `function_call`,
    Responses function, MCP and custom tool calls) is held until it closes and
    released whole. Its arguments are screened as JSON text and then value by
    value.
  - With tool-call rules only, text is passed on as it comes; a call still waits
    until it is complete.
  - Summary events (`*.done`, `response.completed`) are rewritten to match. Text
    that first appears in one and matches a block rule ends the stream.
  - Nested values that a provider adds to a Chat delta, such as
    `reasoning_details`, are screened chunk by chunk only.

  An output block ends the stream the way the dialect already does —
  `stop_reason: "refusal"` + `message_stop`, `finish_reason: "content_filter"`
  + `[DONE]`, or `response.incomplete` with `content_filter`. Text already sent
  cannot be recalled.
- Usage is always metered from the provider's own bytes, so an output block is
  charged for the tokens the provider produced. Only input blocks are free.

## Records

`guardrail_events`: one row per match — policy and version, ruleset version,
rule, entity, action, stage, JSON path, route, model, key, user, client. The
matched value is stored only when the organization turns on **Log matched
content** (≤ 256 characters; secrets never), and only for new matches.
Retention is per organization (default 30 days, hourly sweep). Events go
through a bounded, non-blocking buffer; drops are counted, never blocking.

## API

Organization (`/v1/admin/active-org`, `org.admin`, management-class keys only):

```
GET    /guardrails                         overview (feature, enforcement, policies, 7-day stats)
POST   /guardrails                         create      GET /guardrails/meta    catalog + presets
GET|PUT|DELETE /guardrails/:policyId       PUT needs the current version (409 version_conflict)
POST   /guardrails/:policyId/default       GET /guardrails/:policyId/history   POST …/revert {version}
POST   /guardrails/test                    sandbox: no forward, no event, no charge
GET    /guardrails/bindings                PUT|DELETE /guardrails/bindings/:apiKeyId {policy_id,key_name}
GET    /guardrails/events[/stats|/export]  POST|DELETE /guardrails/events/:eventId/false-positive
GET|PUT /guardrail-settings                POST /guardrail-settings/rotate-cloak-key
```

The export is a CSV of the newest matches. A file cut at the row limit has the header
`X-Tokevo-Export-Truncated: true`; a read that fails part way answers an error and no file.

Platform (`admin.workspace.manage`, counts only):

```
GET /v1/admin/organizations/:id/guardrails   GET /v1/admin/guardrails/organizations
GET|PUT /v1/admin/guardrails/platform        {"enforcement":"enforce|flag_only|off"}
```

Configuration: `TOKEVO_GUARDRAILS_CLOAK_SECRET` (core; sensitive; empty
disables cloak).

## Limits

- Pattern detection, not understanding: unlabelled names and free-text
  addresses are not detected; no NER model is wired in.
- Measured on keyword-dense text with secrets and seven PII entities on one
  4-vCPU core: about 0.8–1 ms for 4 KiB (`BenchmarkInput4K`) and 35–40 ms for
  256 KiB (`BenchmarkInput256K`);
  the generic API-key rule over code is the main cost.
- `BenchmarkStream4K` measures a 4 KiB answer streamed in 4-byte deltas: about
  25 ms of CPU over the whole stream.
- Streamed output can only be cut, not recalled.
- There is no team scope and no platform baseline policy.

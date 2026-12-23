# Insights data model and calculations

Where every figure in Insights comes from and its exact formula. Update this file in the same pull request as a
change to the parser, the fold, the reconciler or the read queries. Paths are relative to
`services/core/internal/`.

## The one contract

| Question | Source of truth | Never |
|---|---|---|
| How many requests, tokens and how much money | `token_usage`, written by the inference paths only | Client telemetry |
| What the person did (prompts, tool runs, lines, commits, active time) and what the client *said* it used | Client telemetry (`client_telemetry_events` → `client_sessions.reported_*`) | `token_usage` |
| How the two meet | `session_usage_links` + `client_sessions.metered_*`, **projections of `token_usage`** maintained by the `insights-link` job | A second ledger |

Insights shows both sides, labelled **Metered** and **Client-reported**, and never blends them. Usage analytics never
reads telemetry. Nothing here writes to `token_usage`, pricing, quota or billing.

## Data flow

```
 agent process (one `tokevo launch` = one launch id L)
 │
 ├─ inference request ──► gateway ──► core
 │    X-Client-Name, X-Tokevo-Launch-Id: L     usagemeta.Collect: client_name, launch_id,
 │    body: metadata.user_id / prompt_cache_key  client_session_id, upstream_request_id
 │    response: Request-Id                     └─► token_usage row ───────────────┐
 │                                                                                │
 └─ OTLP export ──► POST /v1/telemetry/users/:id/v1/{logs,metrics,traces}         │
      X-Client-Name, X-Tokevo-Launch-Id        adapter registry (clienttelemetry) │
      resource attr tokevo.launch.id=L         └─► client_telemetry_events        │
                                                     │ fold (same transaction)    │
                                                     ▼                            ▼
                                   client_sessions.reported_*  ◄── insights-link job (every 2 min)
                                   client_sessions.metered_*        session_usage_links (tier per request)
                                                     │
                                                     ▼
                              Insights API reads client_sessions and client_telemetry_events only
```

## Session reconciliation gaps

The summary's `reconciliation` counts come from one snapshot of the filtered `client_sessions`:

| Field | Sessions with |
|---|---|
| `usage_sessions` | `metered_requests > 0` |
| `usage_without_telemetry` | the same, and `events = 0` |
| `telemetry_sessions` | `events > 0` |
| `telemetry_without_usage` | the same, and `metered_requests = 0` |

The page divides each subset by its own denominator; an empty denominator shows as unavailable, not 0%. The figures
weigh sessions, not requests, and do not prorate a session that overlaps the window. Telemetry may legitimately have no
inference, and the link job may lag. They are never proof of a wallet debit.

## Identity at the edge (the request side)

`usagemeta.Collect` (`handlers/inference/usagemeta/usagemeta.go`) stamps three labels on the usage event, and both `token_usage`
writers store them: the bypass writer (`usagetracking.buildTokenUsage`: billing DISABLED, BYOK and other
`ChargeExempt` requests) and the settlement writer (`infra/billing.SettlementUsageWriter`: every admitted request, SHADOW
included). They never affect authorization, pricing or quota.

| Column | Source, first match | Bound |
|---|---|---|
| `launch_id` | Request header `X-Tokevo-Launch-Id` | ≤ 64, label shape |
| `client_session_id` | 1. the body session found by `passthrough.Forward`; 2. headers, in order: `X-Tokevo-Session-Id`, `X-Session-Id`, `Session-Id`, `Session_id`, `X-Conversation-Id`, `Conversation-Id`, `Conversation_id`, `X-Thread-Id`, `Thread-Id`, `Thread_id`; 3. the captured raw body (`middlewares.RawBody`), when no handler read it; 4. `X-Claude-Code-Session-Id`; 5. without a `launch_id` and with a known client, the derived id `conv:<32 hex>` ([below](#derived-conversation-id-conversationfor)) | ≤ 64, label shape |
| `upstream_request_id` | The upstream's `Request-Id`, else `X-Request-Id`, else the gateway's request id | ≤ 128, label shape |

Label shape is `^[A-Za-z0-9][A-Za-z0-9._:/@+\[\]-]*$`. A value that breaks the bound or the shape is **dropped, never
truncated**, because a truncated id would join to nothing.

### Body parsing per dialect (`ClientSessionFromBody`)

| Order | Key | Rule |
|---|---|---|
| 1 | `metadata.session_id`, `metadata.conversation_id`, `metadata.thread_id` | A declared string wins |
| 2 | `metadata.user_id` | JSON with a `session_id`, else Claude Code's `user_<hash>_account_<uuid>_session_<uuid>` |
| 3 | `prompt_cache_key` | Codex sets it to its conversation id |

A malformed or non-object body, or a value over the bound, yields nothing.

### Derived conversation id (`ConversationFor`)

An agent run outside `tokevo launch` often sends no session or launch id. Agents resend their history on every turn, so
the **opening turn** identifies the conversation.

- `ConversationFromBody` hashes the system text and the text of the first `role: user` message that is not a tool
  result. Only text parts count (`text`, `input_text`, `output_text`), so a moving cache breakpoint changes nothing.
- The id is `conv:` plus 32 hex of an HMAC under the session-routing key (`sessionrouting.Keyer.Conversation`), so it
  cannot confirm a guessed prompt.
- It is derived only for a **multi-turn** body. The opening request is linked by window, later turns by `session`.
- It never replaces a client session id or a launch id, and is never derived for an `unknown` client.
- The reconciler tries telemetry sessions by window first; only then does the id build a request-derived session.
- It is a usage label only. Routing never uses it and no upstream sees it.

A compaction that rewrites the opening turn starts a new id. A Responses client that uses `previous_response_id` gets
one id per turn.

### The `Request-Id` response header

`middlewares.RequestID` sets `X-Request-Id` and `Request-Id` to the gateway request id. A passthrough forward lets the
upstream's `Request-Id` through when it sent one (Anthropic does). The usage row records what the client saw, which is
what Claude Code stores as `api_request.request_id`.

### Client name fallback (`clientidentity.FromUserAgent`)

`client_name` is the normalized `X-Client-Name` header (spellings in `clientidentity.Aliases`, mirrored by
`tokenusagerepo.clientExpr`). When it is absent or `unknown`, the User-Agent's product token decides:

| User-Agent product token | client_name |
|---|---|
| `claude-cli` | `claude-cowork` when the entrypoint is `claude-desktop-3p` or `local-agent`, else `claude-code` |
| `omp`, `oh-my-pi` | `oh-my-pi` |
| `opencode` | `opencode` |
| `deepseek-harness`, `dsh` | `deepseek-harness` |
| `pi` | `pi` |
| `codex-tui`, `codex_exec`, `codex_cli_rs`, `codex-cli`, `codex` | `codex-cli` |
| `codex desktop`, `codex_desktop` | `codex-app` |
| `droid` | `droid` |
| `copilot`, `github-copilot`, `copilot-cli` | `copilot` |
| `jan-agent` | `jan-agent` (Jan Desktop's `Jan/<ver>` stays `unknown`) |
| anything else (`curl`, `Mozilla`, `OpenAI/Go`, `codex_vscode`, `codex_sdk_ts`, empty) | `unknown` |

Codex CLI and the Codex app share `~/.codex/config.toml`, so when the header and the User-Agent name different Codex
clients, the User-Agent wins (`clientidentity.Reconcile`).

## The telemetry side: adapter registry

`domain/insights/clienttelemetry/{kind.go,adapter.go,adapters.go}`. Every client is a **table** (`Adapter`): namespaces, name →
kind rules, short names, session keys, token-type spellings and prompt attributes. Adding a client is adding a table. A
name is looked up in the client's table, then in the union of all tables, which also serves a label with no table.

### Canonical kinds

| Kind | Meaning | Folded into |
|---|---|---|
| `user_prompt` | The person asked something | `prompts` |
| `api_request` | One inference call by the client | `api_requests` |
| `api_error` | An inference call failed (client's view) | `api_errors` |
| `tool_result` | A tool ran and returned | `tool_results` |
| `tool_decision` | The person accepted or rejected a tool use | `tool_decisions` |
| `assistant_response`, `session_start`, `session_end`, `turn`, `stream_event`, `span` | Timeline facts | none |
| `api_retries_exhausted`, `api_refusal`, `compaction`, `subagent_completed`, `skill_activated` | Reliability events | `activity/insights` → `reliability` (API only) |
| `token_usage` (metric) | Tokens by `Attrs["type"]` | `reported_*_tokens` |
| `cost` (metric) | The client's own USD estimate | `reported_cost_usd` |
| `lines_of_code` (metric) | Lines `added` / `removed` | `lines_added`, `lines_removed` |
| `commit`, `pull_request` (metric) | Counts | `commits`, `pull_requests` |
| `active_time` (metric) | Seconds active | `active_seconds` |
| `latency` (metric) | A duration distribution | none |
| `unknown` | A name in a known namespace without a rule | none (kept and sampled) |

Canonical `Attrs["type"]` values are `input`, `output`, `cache_read`, `cache_creation`, `reasoning`, `total`, `added` and
`removed`. The adapter's `TokenTypes`, then `genericTokenTypes`, map client spellings onto them; an unlisted one is kept
as sent.

### Per-client tables (`adapters.go`)

The name → kind rules are in `adapters.go`. What a reader cannot see there:

| Client | Namespaces | Notes |
|---|---|---|
| claude-code | `claude_code.` | Short names expand to `claude_code.<name>`. `claude_code.code_edit_tool.decision` is a metric and is not counted |
| claude-cowork | `cowork.`, `claude_code.` | The Claude event names under `cowork.`, and the `claude_code.*` metrics |
| codex-cli, codex-app | `codex.` | Session keys `conversation.id`, `session.id`, `thread.id`, `conversation_id`. See below |
| copilot | `copilot.`, `copilot_chat.`, `gen_ai.` | Session keys `session.id`, `gen_ai.conversation.id`, `conversation.id`, `copilot.session.id`. Names not yet observed |
| oh-my-pi | `pi.omp.`, `omp.`, `gen_ai.` | No session identity, so records fold into the launch session. `pi.omp.agent.run.completed` counts as a prompt. Names not yet observed |
| pi, opencode | `pi.` / `opencode.`, `gen_ai.` | The GenAI table only; OpenCode exports spans |
| jan-agent | `jan_agent.` | `IgnoreSpanOps`. See below |

The shared GenAI table maps `gen_ai.client.token.usage` (type attribute `gen_ai.token.type`),
`gen_ai.client.operation.duration`, `gen_ai.client.inference.operation.details`, `gen_ai.user.message`,
`gen_ai.content.prompt`, `gen_ai.assistant.message`, `gen_ai.content.completion`, `gen_ai.choice` and
`gen_ai.tool.message`.

**Codex**:

- `codex.api_request` and `codex.websocket_request` are `api_error` when the record carries `error.message`, because
  Codex logs a failed call at INFO.
- `codex.turn.token_usage` is stored as `token_totals` and never folded: it has no `conversation.id`. Tokens come from the
  `codex.sse_event` record with `event.kind = response.completed` (`input_token_count`, `output_token_count`,
  `cached_token_count`, `cache_write_token_count`). Its input includes cache reads, so the adapter subtracts them
  (`InputIncludesCacheRead`). The counts are folded and not stored as attributes.
- `codex.turn.cost_microusd` is scaled to USD. `codex.tool.call` is a metric and is not counted.

**Jan Agent** means something different by four kinds:

| Name | Difference |
|---|---|
| `jan_agent.api_error` | **Every run-terminating error**, also with no request in flight |
| `jan_agent.tool_result` | **Includes refused calls** (`decision=reject`); read `Attrs["decision"]` |
| `jan_agent.tool_decision` | One per tool call, **including config auto-accepts** (`decision_source=config`) |
| `jan_agent.active_time.total` | **The agent's top-level run time**, not a person's activity |

A subagent's records keep the parent's `session.id`, so they fold into the parent session. `jan_agent.api_request`
carries `execution_id`, so it never matches the `request` tier. The four token types are disjoint. The counters
`jan_agent.prompt.count`, `.api_request.count`, `.tool.count`, `.compaction.count` and `.telemetry.dropped` repeat log
events and stay unmapped. The names come from Jan's source, not from observed traffic.

**Spans** (any client): `SpanKind(gen_ai.operation.name)` maps `chat`, `generate_content`, `text_completion` and
`embeddings` to api_request; `execute_tool` to tool_result; `invoke_agent`, `invoke_workflow` and `plan` to turn;
anything else to span. With `IgnoreSpanOps` every span is `span`, because the log events already count the work. The
Tools panel's `reported_tool_executions` reads the stored `operation`, so it does count those `execute_tool` spans.

### Name resolution and the `other` rule

A log is classified from the OTLP event name, then the `event.name` attribute, then the body (as a name only, never
stored). A metric uses its name. Each candidate is tried as an exact rule, a short name, then a known namespace (kept
with kind `unknown`). If none is recognised, the record is kept as name `other`, kind `unknown`, with no body and no
unlisted attribute, and counts for nothing.

### Session identity chain (`Adapter.SessionID`)

1. The adapter's `SessionKeys` on the record, then on the resource (default `session.id`, `conversation.id`,
   `gen_ai.conversation.id`, `thread.id`, `session_id`, `conversation_id`): the first label-shaped value ≤ 64.
2. `launch:<launch id>`, when the export carried one.
3. The resource's `service.instance.id`.
4. Empty: the event is stored and folds into no session.

An event's launch id is the `X-Tokevo-Launch-Id` header, else `tokevo.launch.id` (or `tokevo.launch_id`) on the record,
then the resource.

| Field | Keys, first present wins | Bound |
|---|---|---|
| `request_ref` | `request_id`, `request.id`, `api_request.request_id`, `gen_ai.response.id`, `response.id`, `response_id`, `http.response.header.request-id`, `x-request-id` | 128 |
| `prompt_id` | `prompt.id`, `prompt_id`, `turn.id`, `codex.turn.id`, `gen_ai.turn.id` | 128 |

### Prompt text (content capture)

Only a `user_prompt` record carries prompt text, on `Event.PromptText`, which never reaches JSON or
`client_telemetry_events`. It comes from `prompt`, else the last user message in `gen_ai.input.messages`, else
`gen_ai.prompt`, cut to `MaxPromptLength` = 16 384 bytes. Ingest blanks it unless the organization's
`insights_prompt_summaries` switch is on at that moment.

**Request prompts.** A session with a derived id has no telemetry prompts. With `insights_prompt_summaries` on (one-minute
cache; a failed read is OFF), `passthrough.Forward` gives `requestprompthook.Observe` the guardrail-protected body:

- It keeps the conversation's first user message and the newest human turn, for a person's own API key only. An
  assigned agent key stages nothing.
- Turns are staged in `request_prompt_captures`, off the request path, with at most 32 writes in flight. A dropped
  prompt is staged when a later request carries it again.
- Each summariser sweep moves staged rows whose session exists into `client_prompt_captures` (`AdoptRequestPrompts`) and
  blanks the staged text. A prompt sent while a telemetry session of the same owner and key was open is retired without
  a capture, because that session's own export covers it.
- The text-free row stays as the replay ledger until its session row goes, so a resent turn is never summarised twice.
  Unadopted text is deleted after `TOKEVO_INSIGHTS_SUMMARY_CAPTURE_RETENTION` (72 h).

### Allowlisted attributes

`AllowedAttributes` keeps only `start_type`, `terminal.type` → `terminal_type`, `app.entrypoint` → `entrypoint`,
`app.version` / `service.version` → `app_version`, `vcs.repository.name` → `repository`, `type` / `token_type` /
`gen_ai.token.type` → `type`, `tool_name` / `gen_ai.tool.name` → `tool_name`, and `decision` (32 characters). Each value
must pass the label shape and its bound. The record wins over the resource.

### Metrics: delta only, histogram sum

`Numeric` is the point's value, or a histogram's **sum**. The fold adds a point only when it is delta
(`AGGREGATION_TEMPORALITY_DELTA`) and not negative: a cumulative export repeats its running total and would count twice.
The launchers set `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE=delta`.

### Vocabulary sampler

Ingest records the distinct `(client, signal, name, kind)` of each export in `telemetry_vocabulary_samples`, at most
`MaxSamplesPerClientSignal` = 64 names per client and signal. Names only, never values, and a failure never fails an
export. Look there for what a client really sends before you add a rule.

## The session fold (`clientsessions.Fold`)

Runs at ingest, in the transaction that inserts the events, over the rows the insert **actually stored**, so a replay
folds nothing. Events with an empty `session_id` count for nothing. The row id is
`RowID = hex(sha256("<org id>|<user id>|<session id>"))`.

| Column | Formula |
|---|---|
| `started_at` / `last_seen_at` | min / max `occurred_at` |
| `client_name` | First event's client; an `unknown` row takes a later known label |
| `launch_id`, `start_type`, `terminal_type`, `entrypoint`, `app_version`, `repository` | First non-empty value, filled once |
| `models` | Union of non-empty `model` |
| `events` | Count of folded events, all signals |
| `prompts`, `api_requests`, `api_errors`, `tool_results`, `tool_decisions` | Count of kind `user_prompt`, `api_request`, `api_error`, `tool_result`, `tool_decision`, on `logs` and `traces` only |
| `lines_added` / `lines_removed` | Σ delta `lines_of_code` points by type, rounded |
| `commits` / `pull_requests` | Σ delta `commit` / `pull_request` points |
| `reported_input_tokens`, `reported_output_tokens`, `reported_cache_read_tokens`, `reported_cache_creation_tokens` | Σ delta `token_usage` points by type (`reasoning` and `total` are ignored), plus counts a log record carries in `Event.Tokens` |
| `reported_cost_usd` | Σ delta `cost` points, not rounded |
| `active_seconds` | Σ delta `active_time` points |

Metric points never feed the event counters, so a client that sends an event and a counter for one fact is counted once.

`source` is `otel` for a row the fold creates and `api` for one the reconciler creates. It becomes `mixed` when the other
side arrives, and returns to `otel` when the last link disappears.

## The reconciler (`insights-link` job, `domain/insights/insightlink`)

Runs every `TOKEVO_INSIGHTS_LINK_INTERVAL` on every core replica. A tick takes `pg_try_advisory_lock`
(`insightlinkrepo.Exclusive`) and is skipped when another replica holds it. A panic is returned as the tick's error. One
tick, in order:

1. **New rows.** Up to `MaxPasses` = 20 passes of `Batch` = 5000 `token_usage` rows, oldest first: created in the last 93
   days, not linked, with an organization that has the `insights` feature on, a numeric `user_id` and
   `source IN ('proxy','passthrough','image')`.
2. **Re-evaluation.** Up to 5000 links younger than `TOKEVO_INSIGHTS_LINK_LOOKBACK`, not decided within the last interval,
   whose tier is `none` or `window` or whose session is `source = 'api'`. Both the old and new targets are rolled up. An
   organization that switches Insights off keeps its links until the sweep.
3. **Sweep.** Links older than 93 days are deleted and the sessions they pointed at are rolled up again.

### Scan cursor

`insights_link_cursor` (one row per schema) records how far step 1 got. It is a cache: deleting it only causes a full
scan.

- **Full or incremental.** Step 1 scans every id when there is no cursor, the set of opted-in organizations changed,
  `max(id)` is below the floor (the table was restored or truncated), or the last full scan started 30 minutes ago
  (`insightlink.DefaultFullRescan`). Otherwise it reads only `tu.id > scan_floor`.
- **Advance.** The cursor is saved only when the scan drained. The observed `max(id)` becomes a *pending* floor, and the
  floor at the first drained scan at least 10 minutes later (`DefaultCommitSlack`).
- **Why the slack.** Ids are drawn before their transaction commits, so a lower id can appear after a higher one. The
  periodic full scan catches a transaction open longer than the slack, and a link deleted after its row was read.

`BenchmarkP5LinkRunOnceProfile` measures each phase; the `TestP5LinkCursor*Postgres` tests prove that no row is missed.

### Tiers (`Service.Resolve`), strongest first

| Tier | Rule |
|---|---|
| `request` | A telemetry event of the **same organization and user** with a `session_id` whose `request_ref` is the row's `upstream_request_id` or `request_id`, within ±2 h (`RequestRefWindow`), earliest first |
| `session` | The request carries `client_session_id` (a derived `conv:` id waits for the `window` lookup). An existing `otel` or `mixed` session is used as is; otherwise a request-derived row is created or extended |
| `launch` | The request carries `launch_id`. A telemetry session of the same **organization and user** with that launch id, preferring one whose window (±2 min) holds the request, then the nearest start. Otherwise the request-derived row `launch:<launch id>`, the name the telemetry side also uses |
| `window` | The request carries an `api_key_id`. The latest telemetry session of the same **organization, user and key** with `started_at ≤ created_at < last_seen_at + 2 min` (`AttributionSlack`). Otherwise gap sessions, **only when `client_name` is known** |
| `none` | Everything else: a link row with no target, so the row is not read again |

**Gap sessions** (`Sessionize`): requests of one organization, user and key in time order. A request within
`TOKEVO_INSIGHTS_API_SESSION_GAP` of an existing gap session continues it; otherwise a new one starts. The id is
`"api:" + first 24 hex of sha256("<org>|<user>|<key>|<first request unix seconds>")`.

Request-derived rows carry `client_name`, `api_key_id`, `team_id`, `launch_id`, the union of models and a window that only
widens. Their telemetry counters stay 0. One with no summary and no captured or staged prompt answers its summary read
with 404 `summary_no_prompts`; a session with telemetry answers `summary_pending`.

### Rollup (`insightlinkrepo.Apply`, one transaction)

Recomputed for every touched session from its linked `token_usage` rows, and written only when something changed:

| Column | Formula |
|---|---|
| `metered_requests` | `COUNT(*)` |
| `metered_input_tokens`, `metered_output_tokens` | `SUM(prompt_tokens)`, `SUM(completion_tokens)` |
| `metered_cache_read_tokens`, `metered_cache_creation_tokens`, `metered_total_tokens` | `SUM` of `cache_read_tokens`, `cache_creation_tokens`, `total_tokens` |
| `metered_cost_usd` | `SUM(estimated_cost_usd)` |
| `link_quality` | The best tier: request, session, launch, window, none |
| `linked_at` | `now()`, when the row is written |

A session left with no links goes back to zeros and `link_quality = 'none'`; a `source = 'api'` row with no links is
deleted.

The **overlap flag** is computed at read time for `link_quality = 'window'` sessions with a key: another non-`api` session
of the same organization, user and key overlaps this one (±2 min). It marks the figure as an upper bound.

## Token semantics caveat

Under Anthropic's schema the four token classes are **disjoint**; under OpenAI's, `cached_tokens` is a **subset** of
`prompt_tokens`. `total_tokens` is the sum of all four for a consistent report, or `prompt + completion + cache_creation`
when the report contradicts itself (`LimitTokens`). So `metered_input_tokens` and `reported_input_tokens` match on the
Anthropic path and differ by the cached share on OpenAI-style paths. Compare per provider, never across.

## Where each UI number comes from

| Figure | Source and rule |
|---|---|
| Sessions page cost | `metered_cost_usd` tagged `metered` (request, session, launch), `window`, or `window*` when overlapping. With `link_quality = 'none'`, `reported_cost_usd` tagged `client-reported`. `attribution.method`, `.requests`, `.tokens` and `.usage_cost_usd` are the link quality and the metered figures |
| `request-derived` badge | `source = 'api'` |
| KPI **Metered cost** (`attributed_cost_usd`) | `SUM(metered_cost_usd)` over sessions overlapping the window (`last_seen_at ≥ start AND started_at < end`). `previous` is the window of equal length before, only inside retention |
| Sessions, prompts, API calls, errors, lines, commits, PRs, active time, `reported_tokens` | `COUNT(*)` and `SUM(column)` over the same sessions |
| People table cost | Per member `SUM(metered_cost_usd)`; `attribution_overlapping` when a window-quality session overlapped |
| People table active vs wall | `SUM(active_seconds)` vs the seconds of each session inside the window |
| People sparkline / **series** active seconds | Each session's `active_seconds` spread over local days in proportion to its time on each day |
| **series** sessions and prompts per day | Counted on the session's **start** day, shifted by `tz_offset` |
| By-team | Distinct members, sessions, `active_seconds`, `prompts` and `metered_cost_usd` per team |
| Session detail | **Metered by the gateway**: `metered_*`. **Client-reported**: `reported_*` |
| Timeline buckets | Per minute over the session's events, by kind; an old row with `kind = 'unknown'` matches by the end of its name |
| Insights by model / by tool | `api_request` events by `model`; `tool_result` events by `attrs->>'tool_name'`; top 12 |
| Insights reliability, length and prompt distributions (API only) | Counts by reliability kind; sessions bucketed by `clientsessions.LengthBuckets` / `PromptBuckets` |
| Heat maps | Each session's span cut into local hour slots: `active_minutes` is the overlap, `sessions` the distinct sessions |
| Live | `now − last_seen_at ≤ 5 min` |

**Coverage.** `members_with_telemetry` counts distinct users over **all** sessions, request-derived ones included, so a
member with only a request-derived session counts as covered. `telemetry_coverage` is that number divided by the roster
size, at most 1, and only for a query without a model, key, client or person filter.

## Schema reference

The migrations hold types and indexes. What the columns mean:

| Table | Columns |
|---|---|
| `token_usage` | `launch_id`, `client_session_id`, `upstream_request_id`: the join labels above. `record_usage_batch(jsonb)` names them in its INSERT list and its record type; `batch_columns_test.go` pins the order |
| `client_telemetry_events` | `kind` (default `'unknown'`), `launch_id`, `prompt_id`, `request_ref`, bounded by `client_telemetry_refs_shape` |
| `client_sessions` | `source` (`otel`, `api`, `mixed`), `launch_id`, `metered_*`, `link_quality` (`request`, `session`, `launch`, `window`, `none`), `linked_at` |
| `session_usage_links` | `token_usage_id` (PK), `usage_created_at` (the partition key), `organization_id`, `session_row_id` (NULL only for tier `none`; deleted with its session), `tier`, `linked_at` (decision time) |
| `insights_link_cursor` | `id` (always 1), `scan_floor`, `pending_floor`, `pending_at`, `optin_fingerprint`, `full_scan_at`, `updated_at` |
| `telemetry_vocabulary_samples` | PK `(client_name, signal, name)`, `kind`, `seen`, `first_seen_at`, `last_seen_at` |

The last three are granted to the roles that write `token_usage`, never to PUBLIC.

## Configuration

| Setting (core) | Compose passthrough | Default | Effect |
|---|---|---|---|
| `TOKEVO_INSIGHTS_LINK_INTERVAL` | `TOKEVO_CORE_INSIGHTS_LINK_INTERVAL` | `2m` (values under 30 s fall back to 2 m) | Tick cadence; metered figures lag by at most one tick. A tick may run for 5 × interval |
| `TOKEVO_INSIGHTS_LINK_LOOKBACK` | `TOKEVO_CORE_INSIGHTS_LINK_LOOKBACK` | `48h` | How long late telemetry can still upgrade a weak link |
| `TOKEVO_INSIGHTS_API_SESSION_GAP` | `TOKEVO_CORE_INSIGHTS_API_SESSION_GAP` | `30m` | The silence that ends a request-derived session |

All three are `editable-restart`. The first tick backfills up to 100 000 rows; a million rows take about a dozen ticks.

## Launcher matrix (`tokevo-cli`)

One `tokevo launch` mints one launch id (32 hex) and puts it on both sides, as `X-Client-Name` and `X-Tokevo-Launch-Id`
headers and the resource attribute `tokevo.launch.id`. Without a resolved user id no launcher exports telemetry, and the
owned `OTEL_*` keys are cleared in the child.

| Launcher | Inference header carrier | Telemetry carrier | Signals | Prompt capture |
|---|---|---|---|---|
| claude | `ANTHROPIC_CUSTOM_HEADERS` | env `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_RESOURCE_ATTRIBUTES`, http/json | logs + metrics | `OTEL_LOG_USER_PROMPTS=1` |
| codex | TOML `model_providers.tokevo.http_headers` | env headers and resource attrs; `otel.exporter`, `otel.metrics_exporter` | logs + metrics (`otel.trace_exporter="none"`) | `otel.log_user_prompt=<bool>` |
| codex-app | Private config.toml `http_headers` | config.toml `otel.exporter` / `metrics_exporter` headers | logs + metrics | `otel.log_user_prompt=<bool>` |
| claude-cowork | Profile `inferenceCustomHeaders` | Profile `otlpEndpoint`, `otlpProtocol=http/protobuf`, `otlpHeaders`, `otlpAuthMode=inference-credential` | logs + metrics (`otlpTracesEnabled=false`) | `otlpContentCapture=["userPrompts"]` / `[]` |
| copilot | None: no header slot, so the User-Agent names the client | env headers and resource attrs, `COPILOT_OTEL_ENABLED=true`, `COPILOT_OTEL_EXPORTER_TYPE=otlp-http`, `OTEL_SERVICE_NAME=copilot` | logs + metrics | `OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT=true/false` |
| oh-my-pi | models.yml provider `headers` | env, http/protobuf, `OTEL_LOGS_EXPORTER=otlp` | logs | none |
| opencode | `OPENCODE_CONFIG_CONTENT` `provider.tokevo.options.headers`, `experimental.openTelemetry=true` | env, http/protobuf, `OTEL_TRACES_EXPORTER=otlp` | traces | none |
| pi | models.json provider `headers` | env, http/json | logs + metrics | none |
| droid | settings.json `customModels[].extraHeaders` | none | none | none |
| deepseek-harness | settings.yaml `llm-pi-ai.providers.tokevo.headers` | none | none | none |
| jan-agent | env `JAN_CUSTOM_HEADERS` | env, http/protobuf, `OTEL_SERVICE_NAME=jan-agent`, `JAN_AGENT_ENABLE_TELEMETRY=1` | logs, and metrics when Jan's probe reports `otlp-delta` | `OTEL_LOG_USER_PROMPTS=1` |

Prompt capture is read once per launch from `GET /v1/me/org-features`; any failure reads as off, and the launch prints a
notice when it is on.

Codex App, Cowork, Droid and Pi keep the launch id in a configuration file, so a native start of the app reuses the last
one. The request and session tiers still separate those runs; only the launch tier merges them.

## Known gaps

- **Some settled rows carry no join labels**: old rows, and rows the finalizer writes without durable evidence
  (`source = 'settlement_finalizer'`). They link at `window` at best and are never back-filled, because settled rows are
  sealed.
- **Cumulative-only clients** fold no tokens, cost, lines or active time. Check
  `client_telemetry_events.data->>'temporality'` (2 = cumulative) before you suspect the mapping.
- **Droid and DeepSeek Harness** export no telemetry: metered figures only, with no prompts, tools or active time.
- **Copilot, OMP and Jan names are not confirmed by live traffic.** Check `telemetry_vocabulary_samples`; an unmapped name
  folds nothing and breaks nothing.
- **Other inference paths** get `client_session_id` from the body only when the route captured it, and only the passthrough
  recorder stamps `upstream_request_id`.
- **One launch id can hold several telemetry sessions** (`/clear` in Claude Code). A request without a session id goes to
  the one whose window holds it, then the nearest start. Jan's `/new` keeps the process-wide session id.
- **Exports are classified at ingest.** Events received before a client had a table stay `other`. Deploy the server before
  a client starts to send a new label.
- **New client versions rename events.** A new name needs an entry in `adapters.go` and a test in `adapter_test.go`.

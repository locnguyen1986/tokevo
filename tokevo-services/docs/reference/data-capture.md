# Data capture

An organization can record every inference request it sends through Tokevo
together with the **fully reassembled response** — every message, tool
definition, tool call, thinking block, stop reason and usage figure — tagged by
the client, stored in the platform bucket or the organization's own
S3-compatible bucket, indexed for search, and exported as training data.

Capture records are **never billing evidence** and never grant scope. Cost
lives on `token_usage`; join on `execution_id`.

## Switching it on

| Who | Where | What |
|---|---|---|
| Platform admin | Console → Organizations → *org* → Features / Data capture | The `data_capture` feature (off by default). Switching on starts in **metadata only**. |
| Organization admin (`org.admin`) | Web → Settings → Data capture | Mode (`off` · `metadata_only` · `full`), images, redaction, raw SSE, default tags, retention, member opt-out, member self-export, require-tag, destination bucket. |
| Member | `tokevo launch` | Sees a recording notice. `--no-capture` (honoured when the org allows opt-out) or `--capture=metadata` (always honoured). |
| Member | Web → Account → Captured data | Their own counts and, when the organization sets `member_self_export` and the mode is `full`, exports of the requests they sent (see [Members' own exports](#members-own-exports)). |
| Agent manager (`org.agents.manage`, or `team.admin` at the agent's team) | Web → Agents → *agent* → Settings / New agent | The agent's own ceiling: `inherit` · `metadata_only` · `off` (auth `service_accounts.capture_mode`). Lowers only; see below. |

A feature or settings change takes effect within 30 s:
the per-request decision is cached per organization, and the replica that took
the write drops its cache immediately. Every switch, settings, destination,
retry and purge action writes an admin audit entry.

## Tags

`X-Tokevo-Tag` labels a request; see [tags.md](tags.md). The organization's
default tags are merged in (union). `require_tag` captures tagged requests only.

## The decision, per request

```
capture = feature(data_capture) && mode != off
          && !(require_tag && no request tags)
          && !(member_opt_out_allowed && X-Tokevo-Capture: off)
          && agent_cap != off
          && rules(call) != off
mode    = X-Tokevo-Capture: metadata  ⇒ metadata_only (content_omitted = true)
          agent_cap = metadata_only     ⇒ metadata_only (content_omitted = true)
          rules(call) = metadata_only   ⇒ metadata_only (content_omitted = true)
          storage is full               ⇒ metadata_only (content_omitted = true)
```

### Rules, sample and storage limit

`rules` in the settings chooses calls
([ADR-0040](../../../docs/adr/0040-capture-rules-only-record-less.md)):

```json
{ "items": [ { "name": "Research", "record": "full", "api_key_ids": ["…"] },
             { "record": "off", "models": ["claude-haiku*"] } ],
  "rest": "metadata_only", "sample_percent": 100 }
```

| Field | Meaning |
|---|---|
| `record` | `full`, `metadata_only` or `off`. The mode of the organization stays the ceiling |
| `api_key_ids`, `models`, `user_ids`, `team_ids`, `tags` | A rule matches when the call has one value of each field that is set. At least one field is needed |
| `models` | The requested or the served model, in any letter case. A `*` at the end matches the rest |
| `user_ids` | People, and agents by their `principal_user_id` |
| `tags` | The tags of the request and the default tags |
| `rest` | For calls that no rule matches; `full` when it is missing |
| `sample_percent` | 1 to 100: the part of the sessions kept among calls that no rule matches. A call without a session counts as its own |

When several rules match, the one that records least applies. There can be 50
rules with 200 values in each field. `POST …/capture-settings/rules-preview`
counts the calls of the last seven days by what the rules would do, with a size
from the average of the stored records, and lists the models that were used. It
does not know a member's opt-out or an agent's ceiling.

`storage_limit_bytes` (0 for none) is the organization's limit. On the platform
bucket `CAPTURE_PLATFORM_QUOTA_BYTES` applies too, and the smaller one counts.
Core measures records and prompt blocks at their stored size about once a
minute; exports are not counted, and blocks stored before this was measured
count with a quarter of their plain size. `storage` in the settings answer has
`used_bytes`, `limit_bytes` and `state`: `ok`, `near` from 90%, or `full`. When
it is full, calls are recorded as figures without text.

### An agent's ceiling

`agent_cap` is the calling agent's own setting (auth `service_accounts.capture_mode`). `ValidateAPIKey` reads it live with an agent key, the gateway
signs it into the delegation JWT as `tokevo.principal.capture_cap` (only beside
`tokevo.principal.service_account_id`; `inherit` is the claim's absence) and core
reads it in `accept_gateway_jwt` into `Principal.CaptureCap`. `capturehook.Begin`
returns early for `off` (no policy lookup) and otherwise applies
`capture.ApplyAgentCap` after `Decide`, so neither a header, a tag nor
`require_tag` can raise it, and it never turns capture on. A claim value core
does not know reads as `off`. Each request mints a fresh delegation token, so a
change applies to the agent's next request. Personal keys and session callers
never carry a ceiling.

Who may set it: whoever manages the agent (`PATCH /api/auth/service-accounts/{id}`
`capture_mode`, or `capture_mode` on create). Each change writes a
`service_account.capture_mode_changed` audit row with `from` and `to`. An agent's
records are those whose `user_id` is its `principal_user_id`: the agent page
counts them with `GET /captures?user_id=` and purges them with
`POST /captures/purge {from, to, user_id}` (both `org.admin`), both served by
`capture_records_org_user_time`.

An organization with capture off costs one cached map lookup per request and
no buffers.

## Pipeline

```
request path ─ Forward ─► response to client ─► usage row ─► Finish(): one non-blocking send
                                                                │
Stage 1 writer (1 goroutine / replica) ◄────────────────────────┘
  reassemble (Anthropic / Chat / Responses folders) → redact → split prompt
  blocks → hoist media → gzip → INSERT capture_outbox (dedicated pool, batches)
Stage 2 capture-uploader (any replica, FOR UPDATE SKIP LOCKED leases)
  put blocks the bucket lacks → put record → INSERT capture_records + blocks,
  DELETE outbox row (one transaction) · per-destination breaker · dead letters
capture-retention: rows + objects + blocks past retention; Purge on demand
```

* **Response head.** A capturing forward keeps up to `CAPTURE_MAX_RESPONSE_BYTES`
  (8 MiB) of the decoded response, weighed against a per-replica budget
  (256 MiB). When the budget is exhausted the
  record keeps a 64 KiB preview and says `response.omitted: true`.
* **Every forward is a record** — upstream errors, transport failures
  (`transport_error`, status 0), cancelled and cut streams (`partial: true`).
* **Reassembly never touches the request.** An event shape the folder does not
  know sets `reassembly_error` and the raw SSE text is kept for that record.
* **Keep-alives** injected by the streaming layer never reach the capture.
* **Prompt blocks.** `tools`, each `system` block and each message are stored
  once per organization as content-addressed blocks (sha256 of canonical JSON,
  **after** redaction). A record references them; the detail view and exports
  rehydrate. Canonical JSON reorders keys: the store is lossless, not byte-exact.
* **Images and documents** inline as base64, in the prompt or the reply, become `{"$tokevo_blob": sha, ...}`
  sidecars (`images: sidecar`), are dropped with a marker (`drop`) or kept
  (`inline`).

### Guarantees

Capture is **at most once** per request with a bounded, **counted** loss
window, and it never adds latency, connections or memory pressure to an
inference call beyond one channel send and a capped buffer.

| Failure | Inference | Captured data |
|---|---|---|
| Queue full (burst) | none | dropped, counted per org (`dropped_count`) |
| Postgres slow / capture pool busy | none | dedicated pool, 5 s timeouts, counted drops |
| Bucket unreachable / wrong credentials | none | rows wait; breaker; dead letter after 50 attempts (visible, retryable) |
| Pod crash | none | ≤ 250 ms of events lost; outbox rows safe |
| Rolling deploy | none | writer drains to the outbox until the queue has been empty for 200 ms, at most 5 s; anything still queued then is counted as dropped |
| Outbox over `CAPTURE_OUTBOX_MAX_BYTES` | none | inserts stop, counted drops |
| Org destination row unreadable when the record is built | none | record dropped and counted (never written without the org prefix) |

**Staged** = the row is in `capture_outbox` (durable). **Captured** = the object
is in the bucket and the `capture_records` row exists.

**A purge covers its own scope.** It removes the records of the date range (and
person), the staged and dead-letter rows still in `capture_outbox`, the prompt
blocks and media no surviving record of the organization references, and the
sessions and manifests left without a record. Content another record still uses
stays. To decide that, the purge reads the surviving envelopes whose time falls
in a block's first-to-last-seen window, so it takes longer in a large
organization. Finished exports are copies and are not changed; delete them from
the bucket.

**Retention applies to what is stored.** Lowering an organization's retention
shortens the expiry of its stored records in the same transaction, and a staged
record takes the retention in force when it is uploaded; raising it does not
extend stored records. Each sweep also removes, in bounded batches,
sessions that no longer have a record, with their manifests.

**Deletion is object-first.** Retention and purge delete the object, then the
index row — only for objects that are gone (deleted, or already absent: a 404
/ `NoSuchKey` counts as deleted). A failed object delete keeps its row, is
logged at warn and counted, and the next retention sweep retries it (sweeps
walk a keyset, so kept rows never hide the rows behind them; a destination
that fails three deletes in a row is skipped for the rest of that batch). A
purge that could not delete every object answers **502** `purge_incomplete`
with `data.deleted` and `data.failed`; the kept records are exactly what a
repeated purge retries. The audit entry records both counts.

## Storage layout

```
<prefix>/org=<id>/dt=<YYYY-MM-DD>/hour=<HH>/<execution_id>.json.gz   record envelope
<prefix>/org=<id>/blocks/<sha[0:2]>/<sha>.json.gz                     prompt blocks
<prefix>/org=<id>/blobs/<sha[0:2]>/<sha>                               images / documents
<prefix>/org=<id>/exports/<export_id>/...                              exports (see below)
```

Hive-style partitions read directly in Athena, DuckDB and Spark. The platform
bucket is `ARCHIVE_S3_*` under `CAPTURE_S3_KEY_PREFIX` (default `captures`).

With no platform bucket configured, `TOKEVO_CORE_CAPTURE_LOCAL_STORAGE_PATH`
makes a directory on core's disk the platform store instead (Tokevo Lite sets
it to `/data/capture`). The unprefixed catalog key `CAPTURE_LOCAL_STORAGE_PATH`
is accepted only as a legacy alias, with a startup warning; use the runtime
name. The key layout is the same; files are written atomically
with mode 0600, and keys that are absolute or escape the directory are
refused. It suits a single core instance only. A local store cannot presign,
so record and export links become API paths that stream the object through
core under the route's own authorization:
`GET /v1/admin/active-org/captures/exports/:exportId/files/*fileName`,
`GET /v1/me/captures/exports/:exportId/files/*fileName` (the export's owner
only) and `GET /v1/admin/active-org/captures/records/:executionId/raw`. Only a
file listed in that finished export is served.

When both are configured, S3 is preferred, subject to a backend-switch guard.
Core records which backend owns the platform capture objects in the one-row
table `capture_platform_backend` (core migration
`000002_capture_platform_backend`; `backend` is `s3` or `local`), and claims
it at startup, before the platform store is handed to anything (reads,
presigns, deletes and writes alike):

- **A row exists:** it is the owner. The platform store starts only if the
  configured backend matches it.
- **No row:** core claims one, atomically (insert if absent, then read back,
  so concurrent starts settle on one owner). If any platform evidence already
  exists (a capture record, export, session or block stored with the
  `platform` provider, or a pending platform upload in the outbox), the owner
  is `s3`, whatever the bucket is called, because rows older than this table
  can only have come from S3. Otherwise the configured backend is claimed.
  A local directory is claimed only after it has been initialized
  successfully, so a failed local start leaves no claim behind. A missing row
  is thus claimed, never treated as permission to start either backend.

When the recorded owner differs from the configured backend, core does not
start the platform store: its log names both backends and points to the move
procedure below, and platform rows fail to resolve with a clear error instead
of reaching a store that never held them. Adding an S3 bucket to an install
whose objects live in the local directory therefore stops the platform store
rather than silently repointing existing records, sessions, exports and
blocks.

To keep serving the existing objects, keep the current configuration. To move
between backends, which is a manual operator step:

1. Optionally pre-copy the platform objects to the new backend under the
   same keys (`<prefix>/org=<id>/...`; the local directory and the bucket use
   the same layout) while core still runs, to shorten the outage.
2. Stop every core instance and let it drain, and keep all of them stopped
   until step 6. The recorded backend is checked when a store starts, so it
   does not fence a running core: a core left running keeps writing to the
   old backend after the row changes.
3. Make the final copy of every platform object, now that nothing writes.
4. Verify the copy: the same keys and sizes (or checksums) on both sides.
5. Record the new owner, in core's schema, with an upsert keyed by the
   singleton row id. A database upgraded from before the table existed may
   have no row at all: its `s3` owner is inferred from the existing platform
   rows until core first claims it, and a plain `UPDATE` would then change
   nothing. The upsert works in both cases:

   ```sql
   INSERT INTO capture_platform_backend (id, backend) VALUES (1, 'local')
     ON CONFLICT (id) DO UPDATE SET backend = EXCLUDED.backend, recorded_at = now();
   ```

   Use `'s3'` when moving to a bucket, `'local'` when moving to the local
   directory. Then verify the row:
   `SELECT id, backend, recorded_at FROM capture_platform_backend;` must
   return exactly one row, `id = 1`, with the new backend.
6. Change the configuration (for S3, set the bucket and remove
   `TOKEVO_CORE_CAPTURE_LOCAL_STORAGE_PATH`), then start core again.

Records, blocks and export parts are gzip bytes stored as `application/gzip`
with `Cache-Control: no-transform` and **no `Content-Encoding`**. Older
objects may carry `Content-Encoding: gzip`; a proxy in front
of an S3-compatible origin (Cloudflare, for one) decodes such an object for a
reader that does not accept gzip, which is what the AWS SDK declares on every
GetObject, so core received plain JSON under a `.json.gz` key. `Gunzip`
accepts both forms: bytes without the gzip magic number are taken as the
already-decoded object.

### Organization buckets

Any S3-compatible endpoint (AWS, GCS interop, MinIO, R2). The secret is
encrypted with the Claude Pool cipher (`TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY`,
AAD bound to the organization) and never returned. Saving runs a put / get /
delete probe and records `verified_at` or `last_error`. Add a bucket lifecycle
rule matching the retention as a backstop.

Core connects to the endpoint an organization admin types, so it is held to
public, encrypted hosts:

* **At save** (and again whenever a client is built for a stored row), the
  endpoint must be an `https` URL with no userinfo, query or fragment, and its
  host must not be an IP literal in loopback, private (RFC 1918, `fc00::/7`),
  link-local (`169.254.0.0/16`, `fe80::/10` — cloud metadata), CGNAT
  (`100.64.0.0/10`), multicast, unspecified or other reserved space, nor a
  single-label name (`capture-minio`), `localhost`, a `.local` / `.internal`
  name or a metadata host (`metadata.google.internal`). The bucket must not be
  an IP address and the region must be a plain label. Empty endpoint = AWS.
* **At dial time** the organization-destination client refuses any connection
  whose *resolved* address is in those ranges, so DNS rebinding or a bucket
  label that resolves inside the network fails with `endpoint_blocked`. That
  client dials directly (no `HTTP(S)_PROXY`). The platform bucket
  (`ARCHIVE_S3_*`) is operator configuration and is not guarded.
* **Probe errors are generic.** Verify answers `ok: false`, `error`
  ("destination probe failed at put (AccessDenied): check bucket, region,
  credentials and endpoint") and `error_code` — the S3 error code when the
  endpoint returned one, else `endpoint_blocked`, `timeout`,
  `secret_unavailable`, `invalid_destination` or `network`. The raw error
  (hosts, response bodies) is logged server-side only; `last_error` stores the
  generic text.

`CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS=true` (default false, read-only in
the platform console) admits `http` and private hosts and relaxes the dial guard
to refuse link-local addresses only, so the cloud metadata service stays
unreachable (`169.254.0.0/16`, `fe80::/10` and the metadata host names are
refused at save and at dial either way). It exists for a local MinIO such as `http://capture-minio:9000`; never set
it in a shared environment.

## The record (envelope version 1)

```json
{
  "envelope_version": 1, "execution_id": "…", "captured_at": "…",
  "capture_mode": "full", "content_omitted": false,
  "identity": {"organization_id": 1, "user_id": "42", "team_id": 3, "api_key_id": "…"},
  "client": {"client_name": "claude-code", "user_agent": "…", "launch_id": "…", "client_session_id": "…",
             "run_id": null, "workload_class": null, "tags": ["exp-42"], "tags_rejected": 0,
             "request_id": "…", "trace_id": "…"},
  "routing": {"route": "/v1/messages", "dialect": "anthropic_messages", "stream": true,
              "model_requested": "…", "model_upstream": "…", "model_echoed": "…", "provider": "…",
              "credential_source": "provider_key"},
  "request": {"bytes": 41204, "sha256": "…", "headers": {"anthropic-version": "…"},
              "forwarded_diff": {"model_from": "…", "model_to": "…"},
              "body": {"fields": {…}, "tools_ref": "sha", "system_refs": ["sha"], "messages_key": "messages",
                       "message_refs": ["sha", "…"]}},
  "response": {"status": 200, "upstream_status": 200, "terminal_event": "message_stop", "partial": false,
               "truncated": false, "omitted": false, "reassembly_error": null, "final": {…},
               "headers": {…}, "bytes": 18231},
  "usage": {"prompt_tokens": 4, "completion_tokens": 1811, "cache_read_tokens": 39880,
            "cache_creation_tokens": 1102, "cache_creation_1h_tokens": 0, "usage_reported": true},
  "timing": {"started_at": "…", "ended_at": "…", "duration_ms": 8400, "time_to_first_token_ms": 1900},
  "redaction": {"enabled": true, "method": "regex", "version": "v1", "count": 1}
}
```

In `metadata_only` the request body, headers and the response are absent
(`"final": "[OMITTED]"`). Redacted strings read `[REDACTED:<kind>]`.
`request.sha256` is over the request body after redaction when redaction is on
(a digest of the raw bytes would confirm a guessed secret). The redactor skips
only a `thinking` block's `signature` and a `redacted_thinking` block's `data`;
fields with those names anywhere else are redacted.

## Index

`capture_records` (no body bytes): identity, session labels, route/dialect,
models, provider, client, tags (GIN), status/error, partial/truncated flags,
tokens, timing, sizes, object key, `preview` tsvector over the first user turn
and the last assistant text (4 KiB each, `simple` config), `expires_at`.

## What cannot be captured

Token ids and logprobs (no provider API returns them), per-step environment
state, local tool execution (the next request carries the tool result the agent
chose to send), anything a client sends outside Tokevo.

## Configuration

`CAPTURE_ENABLED` (kill switch, default true — the feature is per org),
`CAPTURE_S3_KEY_PREFIX`, `CAPTURE_DB_DSN` (separate Postgres for the outbox; same
migrations), `CAPTURE_MAX_RESPONSE_BYTES`, `CAPTURE_OUTBOX_MAX_BYTES`,
`CAPTURE_PLATFORM_QUOTA_BYTES`, `CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS` (local
development only, see [Organization buckets](#organization-buckets)). Queue sizes,
batches and intervals are fixed in `services/core/internal/config/fixed.go`. See
[generated-environment.md](generated-environment.md).

Locally, `ee/infra/docker/compose.dev.yml` (`--profile capture`) runs
MinIO with a platform bucket and an organization bucket; set
`CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS=true` to point an organization
destination at `http://capture-minio:9000`.

### From request archives

Versions up to v2.7.0 also had request archives (`ARCHIVE_ENABLED`): every request of every organization, written to
the same bucket without redaction or retention. Data capture replaced them. The `ARCHIVE_S3_*` connection settings
keep their names and are the platform bucket of data capture; the other `ARCHIVE_*` settings are ignored, with a
warning at startup. To keep recording, turn on the `data_capture` feature for each organization and choose the mode
`full`.

Existing archives stay in the bucket under `ARCHIVE_S3_KEY_PREFIX` (default `archives`), one JSON file per request
in `<prefix>/<year>/<month>/<day>/<user id>/`. The upgrade drops the `request_archives` table only when it is empty.
Once you no longer need the old archives, delete the objects and then drop the table.

## Sessions, search and labels

A trajectory is a **session**: `session_key` = the client's session id, else
the launch id, else the record itself. A client that sends neither but
continues a conversation gets the derived `conv:` id as its session id
([Insights data model](insights-data-model.md#derived-conversation-id-conversationfor)),
so each conversation is one trajectory rather than one record per request. `capture-manifest` (every 2 min) folds
records into `capture_sessions` and writes
`<prefix>/org=<id>/sessions/<hash>.manifest.json` (record keys, tags, labels,
Insights telemetry counters, governance: consent basis, mode, redaction,
retention). Web → Insights → **Captured data** lists records (tags, person,
model, client, status, time, full-text `q`), opens a record with its
conversation rebuilt from the prompt blocks, and shows sessions as timelines.

**Labels** are post-hoc (`labels[]`, `resolved`, `reward` 0–1, `label_source`
tests · user · llm_judge · heuristic, `note`). They never delete a session;
exports filter on them with flags.

## Exports

`POST /v1/admin/active-org/captures/exports` queues a job (`capture-export`, one
running export per organization). One trajectory per session, written to the
organization's destination under `exports/<id>/`, with `README.md` (a Hugging
Face dataset card: licence placeholder, tags, size, Personal and Sensitive
Information, source data producers, unavailable fields) and `manifest.json`
written **last**. A record the export selected but could not read back from the
bucket is left out and counted: `skipped` on the export row, in `manifest.json`
and on the Exports page, with the first 20 logged at warn. A record with a
prompt block that could not be read is written with a `$tokevo_missing_block`
marker in its place and counted there too. Each record is read from the bucket
it was written to, so an export taken after a change of destination covers the
earlier records. An export whose every record was unreadable **fails** with the cause
rather than finishing `done` with an empty dataset.

| Format | Files | Shape |
|---|---|---|
| `atif` (default) | `data/part-NNNNN.jsonl.gz` | ATIF v1.8 trajectory per line: `agent.tool_definitions`, a `source: system` step, user steps, agent steps with `reasoning_content`, `tool_calls`, `observation.results`, `metrics`; compaction as a system step with `extra.context_management`; `extra._tokevo` metadata |
| `trl` | `data/part-NNNNN.jsonl.gz` | `{messages, tools, _tokevo}` in the OpenAI convention; `tools` and tool-call `arguments` are JSON strings; per-message `loss` (assistant true); one line per compaction segment |
| `sharegpt` | `data/part-NNNNN.jsonl.gz` | `{conversations:[{from, value}], system, tools}` with `<think>`, `<tool_call>`, `<tool_response>` tags (lossy) |
| `native` | `data/part-NNNNN.jsonl.gz` | the rehydrated envelopes, one per line |
| `lerobot` | `data/chunk-000/file-000.parquet`, `meta/episodes/chunk-000/file-000.parquet`, `meta/tasks.parquet`, `meta/info.json` | episode = session, frame = request; `episode_index, frame_index, index, timestamp, task_index`, `messages`/`response` JSON-string columns, `next.success` = `resolved` |

Filters (flags): `resolved_only`, `max_turns`, `max_tokens`, `drop_limit_exits`,
`one_per_task` (by `task:*` tag), `strip_ephemeral_system`. Media: `ref`
(typed `tokevo-blob:<sha>` references), `inline` (data URIs with the recorded
media type), `omit`; for images in Anthropic and OpenAI chat messages. `native`
writes the stored envelope and ignores the setting.
`annotations: true` attaches the Insights session summary (machine-generated)
when the organization has prompt summaries on.

The export row carries `scope` (`org` or `self`) and, for `self`,
`subject_user_id` (a CHECK keeps the two consistent).
The administrator's list shows every export with its scope and the requester's
email (`created_by_email`).

### Members' own exports

When an organization administrator switches **Members can export their own
data** on (`member_self_export`, default `false`) and the
mode is `full`, any member of the organization can export the requests they sent
themselves from Account → Captured data, with the same formats, filters and media
options. It is not an RBAC permission: the routes below are the caller's own,
like `/v1/usage/me`.

- **Subject.** The server sets the subject to the authenticated caller; the
  client never supplies it. A body whose `user_ids` names anyone else, or that
  asks for `annotations` (summaries can describe other people's steps), or
  whose `session_keys` names a session the member sent no request in, is 400.
- **Record-level scoping.** A self export selects sessions in which the member
  has at least one record and writes **only the member's records** from them.
  In a session someone else also worked in, the other person's requests are
  never selected; the session's title, labels, reward and note (which describe
  the whole session) are left out, and its totals are recomputed from the
  member's records. So **Resolved sessions only** keeps only sessions wholly the
  member's, and the preview counts a shared session as unlabelled. A tag filter
  and the date range are judged on the member's own records, never on a shared
  session's combined tags or window, so another person's tag or later activity
  neither selects a session nor shows in a count. A request still carries the full conversation history the
  member's client sent with it, so if that client resent another person's
  earlier turns (for example after picking up a shared conversation), those
  turns appear as context in the member's trajectory. The export does not trim
  history. Metadata-only records carry no content and are left out
  (the preview counts them as `metadata_only`).
- **Who.** A signed-in session or a personal management-class key, in the
  caller's active organization; any other principal type is refused. The
  gateway pins the organization
  (`ScopeStatic`) and admits management keys only; core refuses inference keys,
  agent keys and service principals, and confirms live membership (fails closed
  with 403 `not_a_member`).
- **Limits.** One queued-or-running self export per member (409
  `export_in_progress`); the organization's single export runner and session
  cap still apply. With the switch off, creating or previewing answers 403
  `member_export_disabled`; the member still lists and downloads exports they
  already made. The worker checks the switch, mode and membership again when it
  picks up a queued self export, so switching member exports off, lowering the
  mode or removing the member fails that export before it writes anything.
- **Visibility.** A member lists and reads only their own self exports; any
  other id is 404. Exports land in the organization's destination under
  `exports/<id>/`, where administrators see them too, marked *Member's own*.
  `manifest.json` carries `scope` and `subject_user_id`; the dataset card says it
  holds one member's requests. Create and read (download links) are audit-logged.
- **Rolling deploys.** A self export's request JSON names a placeholder user
  (`member-self-export`), and the subject lives only in `subject_user_id`. So a
  worker from before self exports existed that claims the job during a rollout or rollback
  selects nothing and writes an empty dataset rather than an organization-wide
  one. Current code ignores the placeholder and never returns it.

## Import from Langfuse

An organization administrator can bring model calls recorded in Langfuse into
data capture (Settings → Data capture → Import from Langfuse). They are
read-only history: searched, opened, grouped into sessions, exported, purged
and expired like captured requests, and never written to `token_usage`,
billing, limits or analytics
([ADR-0029](../../../docs/adr/0029-import-from-langfuse-as-history.md)).

**What is read.** Generations of one project, from
`GET {address}/api/public/v2/observations`: Langfuse Cloud and self-hosted
Langfuse 4 or later. Self-hosted 3 is refused with `unsupported_version`. Spans,
scores, metadata, datasets and prompts are not read. Langfuse can show calls
from its older SDKs up to 15 minutes late.

**Sign-in.** The secret key goes with either the public key (HTTP Basic) or the
project ID (`Authorization: Bearer` and `langfuse-project-id`). The key is held
only in the memory of the replica that runs the import. It is never written to
a database, a log, an answer or an audit entry. When that replica stops, the
import ends as `interrupted`; start it again and stored calls are skipped.

**The address** follows the rules of a capture bucket's endpoint: public https,
no redirect, and a check of the resolved address on every connection. A Langfuse
on a private network, or over http, needs
`TOKEVO_CORE_CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS=true`; the cloud
metadata addresses stay closed. That setting also opens private capture buckets to
every organization, so it fits only a deployment that one organization uses.
The client does not use an outbound proxy.

| Rule | Effect on an import |
|---|---|
| Feature or mode off | Refused; a running import fails with `capture_off` |
| `metadata_only` | Prompts and answers are not requested |
| Redaction, images | Applied before storage, as for a captured request; labels are redacted too |
| Retention | A call keeps its original time. Calls past retention are not stored; the preview counts them |
| `require_tag`, default tags, member opt-out | Not applied |

**One record.** `source` is `langfuse`, `client_name` is `langfuse`, the route is
`import/langfuse` and `user_id` is empty. The execution id is computed from the
organization, project and observation, so a repeated import stores nothing
twice; a call that changed in Langfuse is not updated. `created_at` is the end
of the call. The session is the Langfuse session, or the trace when there is
none. Inputs and outputs in the shape of Chat Completions, Messages or Responses
become a conversation; anything else is kept as text under `raw`, which only the
`native` export carries. The envelope gains `imported`: `source`, `project_id`,
`trace_id`, `observation_id`, `name`, `trace_name`, `user_label`,
`session_label`, `environment`, `reported_usage` and `reported_cost_usd`.
`user_label` is text from Langfuse, never an account, so a purge or export of
one person does not include imported records.

**Limits.**

| Limit | Value |
|---|---|
| Running imports | 1 per organization, 4 per replica |
| New records per import | 100,000; then `limit_reached`, and another import goes on |
| Duration | 24 hours |
| One Langfuse answer | 8 MiB and 60 seconds; a page that is too large is halved, and a single call that is too large is stored without its text (`content_too_large`) |
| Records waiting for upload | the import pauses at 500 for the organization, and fails with `storage_stalled` after 10 minutes without progress |
| Preview | 10,000 calls or 25 seconds, then it says "more than" |

A `429` is followed for as long as `Retry-After` says, up to 10 minutes;
`waiting_until` shows it. The import shares the rate limit of the Langfuse
organization with everything else that calls its API.

Cancel a running import before you purge its range, or it may add records again.
Prompt blocks are aged by the day of upload, so after an import they can stay for
up to one retention period longer than the last record that uses them; a purge
removes them at once.

## Sync to Langfuse

An organization administrator can have captured calls copied to one Langfuse
project (Settings → Data capture → Sync to Langfuse). The record stays in the
organization's destination
([ADR-0039](../../../docs/adr/0039-captured-calls-go-to-langfuse-as-a-copy.md)).

**How it runs.** When the uploader has stored a record, the same transaction
adds a row to `langfuse_sync_records`, if the organization has a sync and the
record matches its `scope`, which has the fields of a rule. The `langfuse-sync` job of core reads waiting rows,
loads the stored record and posts OpenTelemetry spans as JSON to
`{address}/api/public/otel/v1/traces`. It needs Langfuse Cloud or self-hosted
Langfuse 3.22 or later. The address and the two ways to sign in follow the rules
of the import above. Connecting calls `GET {address}/api/public/projects`, which
also gives the name of the project. The secret key is encrypted like a bucket
secret, so the deployment needs `TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY`.

**One call** is one generation.

| In Langfuse | From Tokevo |
|---|---|
| Trace | The run (`X-Tokevo-Run-Id`) with all its calls, otherwise one trace for each call |
| Name of the generation | The client, such as `claude-code` |
| Session | The session key of the record |
| User | The email, or with `people: codes` a code that is stable within the organization |
| Tags | The tags of the record |
| Model, parameters | The upstream model, and the settings in the request body |
| Usage | Input, output, cache read and cache write as separate counts |
| Cost | The metered cost of the request, as `total`; left out when there is none |
| Input | The messages with the system prompt first, and the tools |
| Output | The assistant's message |
| Times | Start, end and first token |
| Level, status message | `ERROR` with the error class and, with text, the error body |
| Metadata | Execution id, provider, client, route, run, launch, team, status, finish reason, user agent, and the name and id of the person |

Images are put back as `data:` addresses, up to 8 MiB for each call. Headers and
raw stream events are not sent. With `content: figures` no input, output, error
body or text parameter is sent.

| Rule | Effect on the sync |
|---|---|
| Mode `metadata_only`, or a member's choice of it | The call is sent without text |
| Mode `off`, member opt-out | Not captured, so not sent |
| Redaction, images | Applied before storage, so Langfuse gets the stored form |
| Purge, retention | A waiting call is dropped. A call already sent stays in Langfuse |
| Records with `source: langfuse` | Never sent |

**When something goes wrong.** An outage, a rate limit or a refused key holds
the whole organization back, from 15 seconds up to an hour, and no call is lost;
`Retry-After` is followed. A call that Langfuse refuses is marked `failed`, and
the others go on; an administrator can try failed calls again. A call that is too
large is sent again without its input, then without its output. A new call waits
15 seconds, and up to two minutes while it has no cost yet. A batch is at most 40
calls or about 3 MiB. Calls stay queued while the sync is paused.

Langfuse shows a call twice when it gets it twice, so Tokevo keeps the list of
sent calls. A new key of the same project keeps that list. Another address or
project starts with an empty one, and needs the key again. A
narrower `scope` takes waiting calls off the list. `past_days` also queues earlier records that were not sent yet.

## API

| Method | Path | Gate |
|---|---|---|
| GET/PUT | `/v1/admin/active-org/capture-settings` | `org.admin`, management key |
| PUT/DELETE | `/v1/admin/active-org/capture-destination` | `org.admin`, management key |
| POST | `/v1/admin/active-org/capture-destination/verify` | `org.admin`, management key |
| POST | `/v1/admin/active-org/captures/dead-letters/retry` | `org.admin`, management key |
| POST | `/v1/admin/active-org/captures/purge` `{from,to,user_id?}` (`user_id` narrows to one person or agent principal; 502 `purge_incomplete` on a partial purge) | `org.admin`, management key |
| GET | `/v1/admin/active-org/captures` | `org.admin`, management key (audit-logged) |
| GET | `/v1/admin/active-org/captures/records/:executionId` | `org.admin`, management key (audit-logged) |
| GET | `/v1/admin/active-org/captures/sessions[/:sessionKey]` | `org.admin`, management key |
| POST | `/v1/admin/active-org/captures/sessions/:sessionKey/labels` | `org.admin`, management key |
| POST/GET | `/v1/admin/active-org/captures/exports[/:id]` · `GET …/exports/preview` | `org.admin`, management key |
| POST | `/v1/admin/active-org/captures/imports/preview` `{base_url, public_key or project_id, secret_key, from, to}` | `org.admin`, management key (audit-logged without the key) |
| POST | `/v1/admin/active-org/captures/imports`, same body; 202, 409 `import_in_progress`, 422 with a `code` when Langfuse refuses | `org.admin`, management key (audit-logged without the key) |
| GET | `/v1/admin/active-org/captures/imports[/:importId]` | `org.admin`, management key |
| POST | `/v1/admin/active-org/captures/imports/:importId/cancel` | `org.admin`, management key (audit-logged) |
| POST | `/v1/admin/active-org/capture-settings/rules-preview` `{rules}` | `org.admin`, management key |
| GET | `/v1/admin/active-org/captures/langfuse-sync`; `data` is null when nothing is connected | `org.admin`, management key |
| PUT | `/v1/admin/active-org/captures/langfuse-sync` `{base_url, public_key or project_id, secret_key?, content?, people?, scope?, past_days?}`; 422 with a `code` when Langfuse refuses | `org.admin`, management key (audit-logged without the key) |
| POST | `/v1/admin/active-org/captures/langfuse-sync/state` `{state: on or paused}` · `…/retry` | `org.admin`, management key (audit-logged) |
| DELETE | `/v1/admin/active-org/captures/langfuse-sync` | `org.admin`, management key (audit-logged) |
| GET | `/v1/me/captures/summary` | any member (self), management key; mode, switch, the caller's own counts and `sent_to` |
| POST/GET | `/v1/me/captures/exports[/:id]` · `GET …/exports/preview` | any member (self), management key; needs `member_self_export` and mode `full` to create; only the caller's own exports |
| GET | `/v1/admin/organizations/:id/capture` | `admin.workspace.manage` (counts only) |
| PUT | `/v1/admin/organizations/:id/capture-settings` | `admin.workspace.manage` |

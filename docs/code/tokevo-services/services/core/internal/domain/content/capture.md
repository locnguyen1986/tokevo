# tokevo-services/services/core/internal/domain/content/capture

## assemble.go

### `DialectAnthropicMessages`

Dialects a record is stored in. The lossless store keeps each dialect's own shape; exports project them onto OpenAI/ATIF.

### `DialectForRoute`

DialectForRoute maps the forwarded path to its dialect.

### `Assembly`

Assembly is a response folded into its dialect's non-streaming shape.

### `Assembly.Final`

Final is the reassembled response object (Anthropic `message`, OpenAI `chat.completion`, Responses `response`), or the JSON body as sent.

### `Assembly.Terminal`

Terminal names the terminal event seen: message_stop, [DONE], response.completed, json, or "" when the stream never reached one.

### `Assembly.Partial`

Partial is true when a stream did not reach its terminal event (client cancelled, upstream cut, truncated capture).

### `Assembly.Error`

Error is set when an event shape was not understood; the caller then keeps the raw SSE text for this record so nothing is lost.

### `Assembly.Preview`

Preview is the last assistant text, for the search index.

### `Assemble`

Assemble folds a captured response body. truncated says the capture cap was hit, which makes any stream partial. It never panics on bad input.

### `parseSSE`

parseSSE splits an event stream into (event, data) pairs. Comment lines and keep-alives are skipped; multi-line data is joined with newlines.

### `foldOpenAIChat`

- `_, _ = c.args[ti].WriteString(str(fn["arguments"]))`: strings.Builder never errors

### `previewOf`

previewOf pulls the last assistant text out of a final object.

## blocks.go

A coding agent resends its whole context on every turn: the system prompt, twenty-odd tool definitions and a messages array that only grows. The request is therefore stored as references to content-addressed blocks (docs §5.7): tools as one block, each system block and each message as its own, hashed over canonical JSON AFTER redaction. The bucket keeps each block once per organization; the record keeps the refs.

### `BlockRef`

BlockRef names a stored block.

### `SplitRequest`

SplitRequest is the request with its repeated prefix factored out.

### `SplitRequest.Fields`

Fields is every top-level request field that is not factored out (model, max_tokens, temperature, metadata, tool_choice, ...).

### `SplitRequest.ToolsRef`

ToolsRef is the tools array as one block.

### `SplitRequest.SystemRefs`

SystemRefs are the system blocks; SystemString is set instead when the caller sent system as a plain string (Anthropic allows both).

### `SplitRequest.MessagesKey`

MessagesKey is the array the conversation lives in: "messages" for Messages and Chat Completions, "input" for Responses.

### `SplitRequest.InputString`

InputString is set when Responses input was a plain string (kept inline).

### `Blob`

Blob is a hoisted image or document.

### `Canonical`

Canonical renders a decoded value as canonical JSON: sorted keys (Go's map encoding), no HTML escaping, numbers as decoded.

### `Hash`

Hash is the hex sha256 of b.

### `Split`

Split factors a decoded request into refs, filling blocks with every block it references (sha → canonical JSON).

### `SplitRequest.refs`

refs are the blocks the split references.

### `storedSplit`

storedSplit reads the split request out of a decoded envelope; false when the record holds no request split into blocks.

- `split.Fields = fields`: Numbers lose their exact form on the round trip above; keep the fields as they were decoded.

### `Join`

Join rebuilds the request object from a split and its blocks. A missing block is replaced by {"$tokevo_missing_block": sha} rather than failing.

### `HoistMedia`

HoistMedia replaces inline base64 images/documents in v with typed blob references (sidecar) or omission markers (drop), returning the blobs. Anthropic `source: {type: base64, media_type, data}` and OpenAI data URLs (`data:image/png;base64,...`) are recognised.

## browse.go

search and browse (org-admin surface)

### `Row`

Row is one captured request as the browse surface lists it: the index row plus the joined person and the metered cost from token_usage.

### `Filter`

Filter narrows a list of records or sessions.

### `Filter.Status`

Status is "ok" (2xx), "error" (everything else) or "".

### `Summary`

Summary totals a filtered list.

### `SessionRow`

SessionRow is one trajectory.

### `Telemetry`

Telemetry is what the Insights side knows about a session (client_sessions).

### `Labels`

Labels are post-hoc outcome labels (docs §3.4).

### `Labels.Validate`

Validate checks a labels write.

### `BrowseRepository`

BrowseRepository is the read side and the session/export tables.

### `BrowseRepository.UserSessionRecords`

UserSessionRecords is SessionRecords limited to one user's records.

### `BrowseRepository.FoldSessions`

FoldSessions upserts capture_sessions from records uploaded since the watermark and returns the sessions whose manifest is due.

### `BrowseRepository.MarkManifest`

MarkManifest records a written manifest; ErrNotFound when the session is gone.

### `BrowseRepository.SelfExports`

SelfExports lists one member's own (scope self) exports, newest first.

### `BrowseRepository.CreateSelfExport`

CreateSelfExport queues a member's own export unless that member already has one queued or running; it reports whether it queued.

### `BrowseRepository.SelfCounts`

SelfCounts counts one member's own records in a window.

### `BrowseRepository.ForeignSessionKeys`

ForeignSessionKeys returns the keys among keys in which the member wrote no record.

### `BrowseRepository.SharedSessionKeys`

SharedSessionKeys returns the keys among keys holding a record by anyone but the member, read live (not from the folded session).

### `BrowseRepository.ClaimExport`

ClaimExport leases one queued (or lease-expired) export, never two of one organization at once. The returned export carries the lease it holds in LeaseUntil: that value is the claimant's fencing token.

### `BrowseRepository.RenewExport`

RenewExport extends a running export's lease, fenced on the lease the caller holds. It returns the new lease, or nil when the lease is no longer the caller's (another worker reclaimed it).

### `BrowseRepository.FinishExport`

FinishExport records the outcome, fenced on e.LeaseUntil. It reports false (and writes nothing) when the lease is no longer the caller's.

### `BrowseRepository.PreviewExport`

PreviewExport aggregates, in one query, the sessions ExportSessions would select with max_turns applied (Sessions, Steps and Labelled; ApproxBytes and UpperBound are the caller's). Filters that need the bodies are not applied, so the counts are an upper bound then.

### `Service.List`

List returns one page of records and the filter's totals.

### `Detail`

Detail is one record with its stored object rehydrated.

### `Detail.RawServed`

RawServed is set when the store cannot presign (local storage): the HTTP layer then links RawURL to its own authenticated raw route.

### `Service.Record`

Record reads one record's object from its bucket and rebuilds the request from its prompt blocks.

### `blockCache`

blockCache memoises blocks across the records of one read (a session's records share almost all of theirs).

### `Service.loadEnvelope`

loadEnvelope reads one record's object and rebuilds its request. missing is how many prompt blocks could not be read; Join marks each in the request.

### `SessionDetail`

SessionDetail is one trajectory with its records.

### `Service.Session`

Session reads one trajectory.

### `Service.SetLabels`

SetLabels stores post-hoc labels on a session.

### `Facets`

Facets are the values the filters can take in a window.

### `FacetUser`

FacetUser is one person with records in the window.

### `Service.Facets`

Facets lists filter values for a window (default: last 30 days).

## convert.go

Exports project every dialect onto one shape — OpenAI chat messages plus tool definitions — because that is what every surveyed trainer and converter reads (docs §7). The lossless per-dialect record stays in the store; this is a view of it.

### `Message`

Message is an OpenAI-convention chat message.

### `Message.IsError`

IsError marks a tool result the agent reported as failed.

### `Message.Loss`

Loss says whether a trainer should learn this turn (assistant turns).

### `ToolCall`

ToolCall is an OpenAI tool call; Arguments is a JSON string.

### `Step`

Step is one inference of a trajectory, normalised.

### `Step.NewInput`

NewInput is what this request added to the conversation since the previous record: user turns and tool results.

### `Step.Response`

Response is the assistant message the model produced.

### `Step.System`

System is the system prompt (set on the first step and at compaction).

### `Step.Compacted`

Compacted is set when the history did not extend the previous one.

### `StepsFrom`

StepsFrom turns a session's rehydrated envelopes (oldest first) into steps.

- `var inputs []Message`: Continuity is judged on what the CLIENT contributed (user turns and tool results): the assistant turns a client resends may differ from what the model produced (thinking dropped, text trimmed, a client that edits history), and that must not read as a compaction.

### `messageKey`

messageKey identifies a client-contributed message across requests.

### `requestMessages`

requestMessages projects a request onto (system, messages, tools).

### `responseMessage`

responseMessage projects a final response onto one assistant message.

### `anthropicTools`

- `out = append(out, m)`: A server tool (web_search, code_execution…): kept as declared.

## download.go

### `ErrPresignUnsupported`

ErrPresignUnsupported is a store's answer to Presign when it has no URL a browser could fetch (local-disk storage on a single-host deployment). The export and record reads then mark their links Served, and the HTTP layer streams the object through its own authenticated routes instead.

### `ErrStorageIntegrity`

ErrStorageIntegrity is a served download refused because the stored object no longer matches what the export recorded (a file truncated or replaced on disk). Nothing is sent: a short file must not pass for a complete one.

### `Download`

Download is a served object: Body streams it (the caller closes it) and Size is its length, or -1 when unknown.

### `Service.ExportFileDownload`

ExportFileDownload opens one file of a finished export in the organization. Only a name the export itself lists is served, and only from a store that cannot presign; anything else, and an export that is not done, is not found.

### `Service.SelfExportFileDownload`

SelfExportFileDownload is ExportFileDownload for one of the caller's own exports, under SelfExportWithLinks' checks: another member's or an administrator's export is not found.

### `Service.exportFile`

- `if f.Bytes > 0 && d.Size >= 0 && d.Size != f.Bytes {`: The export recorded each file's length when it wrote it; a store that reports a different length now holds a damaged file.

### `Service.RecordRawDownload`

RecordRawDownload opens one record's stored object, decompressed: the JSON a presigned raw link would have served (as .json.gz). Like the export files, only a store that cannot presign is served.

### `servedProbeTTL`

servedProbeTTL is the lifetime of the presign probe below; the URL is discarded.

### `openServed`

openServed opens key for a served download. A store that can presign is refused as not found: its links point at the bucket, never at core, so a direct request to the served route must not make core proxy the object.

### `gunzipDownload`

gunzipDownload decompresses d as it streams. Records are always stored as gzip JSON, so an object without a valid gzip header (empty, one byte, truncated inside the header, or not gzip at all) is a damaged object: refused with ErrStorageIntegrity before anything is sent, never served as if it were the JSON itself.

- `zr, err := gzip.NewReader(br)`: reads and checks the whole header

## export.go

### `ExportFilters`

ExportFilters are flags, never deletions.

### `ExportRequest`

ExportRequest is what an admin asks for.

### `ExportRequest.Media`

Media is ref (typed blob references, default), inline (data URIs) or omit.

### `ExportRequest.SubjectUserID`

SubjectUserID makes the export a member's own (scope self): only that user's records are selected and written, even from a session another person also wrote to. Server-set from the caller, never bound from a request body, and stored in its own column rather than in request.

### `ExportScopeOrg`

ExportScopeOrg is an administrator's export of the organization's data.

### `ExportScopeSelf`

ExportScopeSelf is a member's export of the requests they sent.

### `ExportFile`

ExportFile is one object an export wrote.

### `ExportFile.Served`

Served is set when the store cannot presign (local storage): the HTTP layer then links URL to its own authenticated download route.

### `Export`

Export is one export job.

### `Export.Scope`

Scope is ExportScopeOrg or ExportScopeSelf; SubjectUserID is the member a self export is limited to.

### `Export.CreatedByEmail`

CreatedByEmail names who asked for the export (read side only).

### `Export.Skipped`

Skipped counts records the export selected but could not read back from the bucket (object missing, unreadable, undecodable). They are left out of the dataset; an export that skipped everything fails.

### `Export.LeaseUntil`

LeaseUntil is the lease a claimant holds on a running export. It is the fencing token: renewals and FinishExport match on the exact value, so a worker whose lease was reclaimed cannot write over the new claimant.

### `ExportRequest.Validate`

Validate normalises and checks an export request.

### `Service.CreateExport`

CreateExport queues an export. It lands in the organization's current destination.

- `req.SubjectUserID = ""`: An administrator's export is the organization's: a subject is only ever set by CreateSelfExport.

### `Service.newExport`

newExport builds a queued export row for a validated request. It lands in the organization's current destination: only a missing row means the platform bucket; a transient lookup error fails the request rather than writing the organization's export to the platform.

### `Service.Exports`

Exports lists an organization's exports, newest first.

### `Service.ExportWithLinks`

ExportWithLinks returns one export with presigned download links.

### `Service.withLinks`

withLinks presigns a finished export's files.

### `ExportPreview`

ExportPreview is the count an export request would produce.

### `ExportPreview.UpperBound`

UpperBound is true when a filter the index cannot answer (max_tokens, drop_limit_exits, one_per_task) is set: the export applies it to the bodies, so it can select fewer sessions than counted here.

### `ExportPreview.MetadataOnly`

MetadataOnly counts a member's own selected records that hold no content (sent with --capture=metadata, or recorded in metadata-only mode): an export skips them. Self scope only.

### `approxStepBytes`

approxStepBytes is the preview's per-step size estimate.

### `Service.PreviewExport`

PreviewExport counts sessions and steps an export would select (before the per-trajectory filters that need the bodies), in one aggregate query: the export dialog calls it on every (debounced) change.

### `Exporter`

Exporter runs queued exports one at a time per replica (row lease).

### `Exporter.lease`

lease is how long a claim lasts without renewal; a running export renews it every lease/3.

### `NewExporter`

NewExporter builds the export job.

### `errExportLeaseLost`

errExportLeaseLost aborts a running export whose lease another worker took.

### `exportLease`

exportLease heartbeats one claimed export's lease until released. The held value changes on every renewal; it is what FinishExport fences on.

### `exportLease.release`

release stops the heartbeat, waits for it, and returns the lease held and whether it was lost.

### `Exporter.holdLease`

holdLease renews e's lease every lease/3 with the value last held. A renewal that finds the lease gone (reclaimed), or a lease that runs out while renewals fail, cancels the run.

### `Exporter.RunOnce`

RunOnce claims and runs one export; it reports whether it found one.

- `x.log.Info().Str("export", e.ID).Msg("capture export lease lost (reclaimed, or expired unrenewed); result n...`: Losing a lease is ordinary on N replicas: the row may have a new claimant, and this run's result must not overwrite it.

### `Trajectory`

Trajectory is one exportable session.

### `Annotation`

Annotation is the machine-generated Insights summary of a session.

### `AnnotationSource`

AnnotationSource reads Insights summaries (optional on the repository).

### `Exporter.run`

- `sources := svc.newStoreCache()`: A record is read from the bucket it was written to, which is not the export's when the organization's destination changed in between.
- `e.Skipped++`: Counted and logged, never silent: a dataset missing content must say so on the export row.
- `read := 0`: records loaded from the bucket, whether or not a filter later kept their session
- `recs, err = br.UserSessionRecords(ctx, e.OrganizationID, se.SessionKey, subject, 2000)`: A member's own export: their records only, whatever else the session holds, and session facts recomputed from them.
- `return fmt.Errorf("every selected record was unreadable (%d skipped); last error: %w", e.Skipped, lastSkip)`: Every selected record was unreadable: the dataset would be empty with a clean state. Fail with the cause instead. Readable records whose sessions a filter then dropped are not this case; that export finishes done with its skipped count.

### `skipLogLimit`

skipLogLimit bounds per-record skip warnings for one export; the total is logged once at the end and stored on the row.

### `keep`

keep applies the export flags to one trajectory.

### `mediaSource`

mediaSource is where a hoisted blob is stored and what it holds.

### `mediaSources`

mediaSources are the blobs a session's envelopes reference, by hash.

### `resolveMedia`

resolveMedia rewrites blob references in a trajectory's messages to typed references (ref), data URIs (inline) or an omission marker (omit). A blob that cannot be read stays a reference. An image is either a typed reference already (mediaRef) or, in an OpenAI chat body, the object HoistMedia left in place of its URL.

### `exportWriter`

exportWriter writes parts (rolled at ~64 MiB), then the dataset card, then manifest.json LAST: a reader that finds the manifest finds every part.

## formats.go

### `trajectoryMeta`

trajectoryMeta is the `_tokevo` block every exported trajectory carries: the union of what the published agent datasets carry (docs §7).

### `toATIF`

- `for i := len(steps) - 1; i >= 0; i-- {`: Observations belong to the agent step that made the calls; ATIF attaches them there. Find the last agent step.

### `segments`

segments splits a trajectory at compaction boundaries: each segment is one self-consistent conversation.

### `toTRL`

toTRL emits one line per segment: {messages, tools, _tokevo}, with tools and tool-call arguments as JSON strings so Arrow never sees a struct union across rows.

## import.go

Import from Langfuse (ADR-0029): the types, the limits and what a caller may send.

### `LangfuseAccess`

The key lives in this value and nowhere else. Its JSON tags and its String and GoString keep the key out of a log line that prints the value by mistake.

### `importMessages`

Every text an administrator reads about a failed import. Langfuse's own answer is never repeated: the address is user input, so its body could be anything.

### `NormalizeLangfuseURL`

Accepts what people copy: a trailing slash, or the address with /api/public. A base path is allowed because a self-hosted Langfuse can sit under one. The origin follows ValidateEndpoint, the same rule as a capture bucket.

### `langfuseExecutionID`

The same observation always gives the same id, so a repeated import finds it stored. The organization is part of it because an execution id is unique across the deployment.

## import_langfuse.go

One Langfuse generation as a capture event.

### `ImportedFrom`

What Langfuse said, kept inside the record. The cost is a string for display. It must not be copied to the index, whose cost is joined from token_usage.

### `langfuseEvent`

UserID stays empty: a Langfuse user is a label the application chose. The labels are redacted here because Build redacts the bodies only.

### `langfuseSession`

The project is part of the key, so two projects with the same session name stay apart. A name with other characters is hashed because the key goes into a path and an object name.

### `importTags`

The shape the gateway accepts for X-Tokevo-Tag, repeated here because a domain package may not import the handler package that owns it.

### `langfuseValue`

Langfuse sends inputs and outputs as strings that often hold JSON. A string that is only a number or a boolean stays text. NUL is removed because Postgres refuses it in text and jsonb.

### `langfuseContent`

The request and the response are recognised apart, then brought to one dialect, because the drawer and the exports read both with the record's dialect. What is not recognised is kept under `raw`.

## import_run.go

### `Importer`

Runs imports in the replica that accepted them, because only that one has the key. Stop cancels them, and they end as interrupted.

### `importDecision`

Capture mode, redaction and retention apply. The tag rule and a member's opt-out do not: they are choices made while sending a request.

### `Importer.Create`

It asks Langfuse for one row first, so a wrong key or address is an answer to the form and not a failed import. The place in `running` is taken before the row is inserted, so Stop cannot miss an import that is about to start.

### `Importer.Preview`

Counts by reading ids, because Langfuse's metrics API allows too few calls a day on the free plan.

### `Importer.run`

The final writes use their own context, since the import's own is over by then. A cancelled import already has its state, so only the counts are saved.

### `importRun.waitForRoom`

The import shares the outbox with captured requests. Waiting here keeps the outbox small, so captured requests are never dropped because of an import.

### `importRun.fetch`

Langfuse caps an answer at 5 MB, so a page of long prompts needs fewer rows. The page grows again after three good answers. A single row that is still too large is read without its text.

### `importRun.store`

Rows already stored are looked up before they are built. InsertOutbox alone would not notice a record that has already left the outbox.

## lerobot.go

The LeRobot v3 view (docs §7): episode = session, frame = one request/ response pair. Every frame carries LeRobot's index columns; messages are a JSON string column so Arrow sees one type across rows.

Frames are STREAMED: each goes straight into a parquet.GenericWriter, row groups are flushed once their buffered text passes lerobotRowGroupBytes, and the data file is closed and uploaded once it passes lerobotFileBytes (never mid-episode: v3 keeps an episode inside one file). Frame data is bounded by one row group plus one data file, however many sessions an export has; the episode rows and the task list are small per session and are still held until finish, so they grow with the session count. Files land at data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet, lerobotChunkSize files per chunk directory, and every episode row records the file that holds it (data/chunk_index, data/file_index) and its global frame range (dataset_from_index, dataset_to_index).

### `lerobotChunkSize`

- `lerobotChunkSize     = 1000`: data files per chunk directory (info.json chunks_size)

### `lerobotFileBytes`

- `lerobotFileBytes     = 64 << 20`: roll the data file once it passes this (data_files_size_in_mb)

### `lerobotRowGroupBytes`

- `lerobotRowGroupBytes = 8 << 20`: flush a row group once its buffered frame text passes this

### `lerobotPut`

lerobotPut uploads one finished file of the dataset.

### `lerobotWriter.fileBytes`

thresholds (the constants above; smaller in tests)

### `lerobotWriter.fileIndex`

- `fileIndex int`: the data file being written (global, across chunks)

### `lerobotWriter.pending`

- `pending   int`: frame text buffered in the open row group

### `newLeRobotWriter`

- `w.data = parquet.NewGenericWriter[lerobotFrame](&w.dataBuf, parquet.WriteBufferSize(0))`: No bufio stage: the output is already memory, and an unbuffered writer keeps dataBuf.Len() an exact measure of the flushed file.

### `lerobotWriter.add`

- `if w.dataBuf.Len()+w.pending >= w.fileBytes {`: Roll between episodes only: an episode never spans two files.

### `lerobotWriter.rollData`

rollData closes the open data file, uploads it and starts the next one.

### `lerobotWriter.finish`

finish uploads the last data file (an empty one if the export selected nothing, so the dataset always has one), then the metadata.

## manifest.go

### `Manifester`

Manifester folds capture records into capture_sessions and writes one session manifest per changed session to the bucket (docs §4.7): the ordered record keys, tags, labels, telemetry counters and the governance fields a dataset card needs.

### `NewManifester`

NewManifester builds the job.

### `Manifester.Pass`

Pass folds and writes due manifests; it returns sessions folded and manifests written.

- `folded, err := br.FoldSessions(ctx, since.Add(-2*time.Minute))`: A small overlap: a record whose upload committed during the last pass is folded again, which the upsert makes harmless.

### `Manifester.write`

- `return deleteObject(ctx, store, key)`: The session was deleted while its manifest was being written.

## model.go

Package capture records inference requests and their reassembled responses for organizations that opted in (organization feature data_capture), stages them durably in Postgres and delivers them to the platform bucket or the organization's own S3 (docs/reference/data-capture.md).

The request path does one non-blocking channel send; everything else — reassembly, redaction, prompt-block hashing, gzip, the outbox insert and the upload — runs off it. Capture is at-most-once with a bounded, counted loss window, and it is never billing evidence.

### `Mode`

Mode is what an organization keeps.

### `ModeMetadataOnly`

ModeMetadataOnly keeps identity, model, tags, tokens, timing and status; no prompt or response content.

### `ModeFull`

ModeFull keeps every message, tool definition, tool call, thinking block and the reassembled response.

### `Images`

Images is how inline images and documents are stored in full mode.

### `MemberChoiceHeader`

MemberChoiceHeader is the member's per-request capture choice, sent by `tokevo launch --no-capture` (off) or `--capture=metadata`.

### `Settings`

Settings is an organization's capture policy (org_capture_settings). An organization with the feature on and no row resolves to DefaultSettings.

### `Settings.MemberSelfExport`

MemberSelfExport lets every member export the requests they sent themselves (/v1/me/captures/exports). Off by default.

### `DefaultSettings`

DefaultSettings is what switching the feature on means before an admin has chosen anything: metadata only, 90 days, opt-out allowed, redaction on.

### `MaxRetentionDays`

MaxRetentionDays bounds retention (matches the column CHECK).

### `ErrInvalid`

ErrInvalid marks a settings or destination value the caller must fix.

### `Settings.Validate`

Validate checks a settings write.

### `Destination`

Destination is an organization's own bucket. SecretAccessKey is plaintext only in memory, on the way in (a write) or out (building a client).

### `regionShape`

regionShape keeps the region a host label: the SDK builds the AWS host from it when no endpoint is set.

### `Destination.Validate`

Validate checks a destination write. The secret is required on create and optional on update (an empty one keeps the stored secret).

### `ValidateEndpoint`

ValidateEndpoint checks an organization-supplied S3 endpoint. The server connects to it (uploads, the verify probe, retention deletes), so by default it must be an https URL on a public host: no userinfo, no query, and no IP literal or well-known name that reaches loopback, private, link-local (cloud metadata), CGNAT, multicast or unspecified space. allowPrivate (CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS, local development against MinIO) admits http and private hosts, but never link-local or cloud metadata ones: no bucket lives there. The name check is only the first line: the organization-destination client re-checks every resolved address at dial time (DNS rebinding), see infra/capturestore.

- `if (u.Path != "" && u.Path != "/") || strings.HasSuffix(u.Host, ":") {`: A path or an empty port is never part of an S3 endpoint; both are how a mangled value ("http://a:b//c") slips past a host check.

### `blockedHostname`

blockedHostname reports names that resolve inside the deployment: single labels (docker/k8s service names), localhost, cluster-local and cloud metadata names.

### `metadataHostname`

metadataHostname reports the well-known cloud metadata names.

### `MetadataAddr`

MetadataAddr reports link-local space (169.254/16, fe80::/10), where cloud metadata services answer. It is refused even with private endpoints allowed.

### `blockedPrefixes`

blockedPrefixes are the non-public ranges netip's predicates do not cover.

### `BlockedAddr`

BlockedAddr reports an address an organization destination must never reach: loopback, private (RFC 1918, ULA fc00::/7), link-local (169.254/16 and fe80::/10, where cloud metadata lives), multicast, unspecified, CGNAT and the other non-public ranges above.

- `if b := ip.As16(); ip.Is6() {`: NAT64 and 6to4 addresses carry an IPv4 address; judge that one.

### `ErrEndpointBlocked`

ErrEndpointBlocked is returned when a connection to an organization destination resolved to an address BlockedAddr refuses.

### `Destination.MaskedAccessKey`

MaskedAccessKey shows the first four and last four characters.

### `Decision`

Decision is the per-request outcome of the policy.

### `Decision.ContentOmitted`

ContentOmitted is set when the member asked for metadata only on a full-mode organization.

### `ApplyAgentCap`

ApplyAgentCap lowers a decision to an agent's own capture ceiling (contract/capturecap, carried by the tokevo.principal.capture_cap claim). It runs after Decide, so nothing in the request (header, tags, require_tag) can raise it: Off records nothing, MetadataOnly drops content from a full decision, Inherit leaves the decision alone. It never turns capture on.

### `Decide`

Decide applies the member's header to an organization's settings. The rule (docs §5.1): feature on and mode not off; a member's "off" is honoured only when the organization allows opt-out; "metadata" always is; require_tag captures tagged requests only.

## ports.go

### `ErrNotFound`

ErrNotFound is returned for a missing settings, destination or record.

### `ErrBlockGone`

ErrBlockGone is returned when a block an upload relied on was deleted before the upload completed; the retry uploads it again.

### `OutboxRow`

OutboxRow is one staged record claimed by the uploader.

### `Stats`

Stats are an organization's capture counters.

### `Repository`

Repository is the capture store (infra/database/repository/content/capturerepo).

### `Repository.ClaimOutbox`

ClaimOutbox leases up to limit due rows (FOR UPDATE SKIP LOCKED) by pushing next_attempt_at past lease, so concurrent uploaders take disjoint rows.

### `Repository.CompleteOutbox`

CompleteOutbox writes the index row, records the blocks now present and deletes the outbox row, in one transaction. known are the blocks the caller did not upload because KnownBlocks had them; when one was deleted since, nothing is written and the error wraps ErrBlockGone.

### `Repository.KnownBlocks`

KnownBlocks returns which of shas the organization's destination already has.

### `Repository.Expired`

Expired returns records past expires_at after the cursor, ordered by (expires_at, execution_id). It deletes nothing: DeleteRecords removes the index rows whose objects are gone.

### `Repository.DeleteRecords`

DeleteRecords removes index rows and folds the sessions they belonged to again from the records that remain.

### `Repository.StaleBlocks`

StaleBlocks returns blocks whose last_seen is older than their organization's retention, after the given block in key order.

### `Repository.StoredBlocks`

StoredBlocks returns the rows of the given blocks that exist.

### `Repository.RemoveBlock`

RemoveBlock runs deleteObjects and then deletes the block's row, holding the row so that no upload can start to rely on the block in between. It does nothing and returns false when last_seen is no longer b.LastSeen.

### `Repository.EmptySessions`

EmptySessions returns sessions with no record left after the given one in key order, one organization's or (orgID 0) every organization's. DeleteEmptySession removes the row unless a record arrived meanwhile.

### `Repository.DeleteStaged`

DeleteStaged deletes the scope's records that wait for upload, dead letters included, and returns how many.

### `Repository.RecordsOutside`

RecordsOutside returns the records of the scope's organization that the scope does not cover, stored at provider and uploaded in [from, to], newest upload first, after the cursor.

### `Repository.RecordsInRange`

RecordsInRange returns (without deleting) one org's records created in [from, to) after the cursor, ordered by (created_at, execution_id). A non-empty userID narrows it to that principal's records (one person, or one agent's backing principal).

### `RecordCursor`

RecordCursor is a keyset position over capture_records: At is expires_at (Expired), created_at (RecordsInRange) or uploaded_at (RecordsOutside). The zero value starts at the beginning.

### `StoredBlock`

StoredBlock is one block an organization's destination holds. Each upload that uses the block moves LastSeen.

### `EmptySession`

EmptySession is a session none of whose records remain.

### `EmptySession.ManifestKey`

ManifestKey is empty when no manifest write was recorded.

### `ObjectStore`

ObjectStore is one bucket (+ key prefix). Delete of an absent key returns nil or an error wrapping ErrNotFound.

### `ObjectOpener`

ObjectOpener is an ObjectStore that can stream an object instead of buffering it whole (Get). The served download routes use it when the store implements it. size is the object's length, or -1 when unknown; the caller closes the reader.

### `StoreFactory`

StoreFactory builds object stores: the platform bucket, and a bucket from an organization's (decrypted) destination.

### `Cipher`

Cipher is the at-rest cipher (infra/claudepool.Cipher satisfies it).

### `FeatureChecker`

FeatureChecker answers whether an organization has a feature on (organization.Service satisfies it).

### `FeatureKey`

FeatureKey is the organization feature that switches capture on.

## purge.go

### `PurgeIncompleteError`

PurgeIncompleteError reports a purge that removed some records but could not delete the objects of others; those index rows are kept, so repeating the purge retries exactly them.

### `PurgeScope`

PurgeScope names the records one purge removes: an organization's, created in [From, To), only UserID's when it is set.

### `purgePage`

purgePage is how many records one purge step handles, and purgeReaders how many objects it reads at once.

### `Service.Purge`

Purge deletes an organization's records in [from, to), only userID's when it is set (an agent's backing principal, say), with everything that holds their content: records still waiting for upload, the prompt blocks and media no other record uses, the objects, and the sessions left without a record.

Content goes before the row that leads to it: a record whose object or blocks could not be deleted, or whose blocks could not be checked, keeps its row. Any such row makes Purge return \*PurgeIncompleteError together with the count that was deleted, and repeating the purge retries exactly those.

- `inUse := map[string]map[string]bool{}`: provider → blocks a kept record uses

### `Service.purgeBlocks`

purgeBlocks deletes the blocks and blobs the given records reference and no record outside the scope does. It returns the records that may go now, and how many must stay because some of their blocks could not be deleted or checked.

### `refWindowSlack`

refWindowSlack widens a block's first_seen..last_seen window: both are transaction start times, so two uploads that overlap can record them out of order.

### `Service.purgeCandidates`

purgeCandidates deletes every wanted block no surviving record references, adds the referenced ones to inUse, and returns those it could not settle.

Nothing indexes which record uses which block, so the surviving records' envelopes are read. A record touches its blocks when it is uploaded, so only records uploaded within a block's first_seen..last_seen can use it, and the newest of those are read first: a block that is still in use was touched last by a record that is still there, or by one just before it.

- `for sha, b := range open {`: This record may use any block of its window: keep them all.

### `Service.removeBlock`

removeBlock deletes one block's object (or the blob under the same hash) and its row, unless an upload touched it since it was read.

### `Service.deleteEmptySessions`

deleteEmptySessions deletes sessions that have no record left, manifest first: one organization's, or every organization's when orgID is 0. pages bounds the pass; 0 means no bound. A session whose manifest could not be deleted keeps its row for the next pass.

### `refReader`

refReader finds which blocks and blobs stored records reference.

### `refReader.blobs`

blobs memoises the blobs each block's content references: the records of a session share almost all of their blocks.

### `refReader.records`

records reads the references of each row, in order.

### `refReader.record`

record is every block and blob one envelope references, those inside its blocks included. An object that is absent or is not an envelope references nothing; one that could not be read is an error.

### `collectBlobRefs`

collectBlobRefs adds every hoisted blob v refers to (blobRef).

## record.go

### `EnvelopeVersion`

EnvelopeVersion is the capture record schema version.

### `Event`

Event is everything the request path hands over: buffers that already exist (the raw body, the captured response head, the usage figures) and the labels usagemeta stamped. Building the stored record from it happens in the writer goroutine, never on the request path.

### `Event.Request`

Request is the caller's body as sent. ForwardedModel/IncludeUsageForced are the only two edits a forward may make, recorded as a diff.

### `Event.Dialect`

Set for imported calls, which have no forwarded path to read the dialect from.

### `Event.ResponseOmitted`

ResponseOmitted is set when the memory budget was exhausted and only a preview head was kept.

### `Event.ReservedBytes`

ReservedBytes is the memory-budget weight this event holds until the writer has built it.

### `IndexRow`

IndexRow is one capture_records row (no body bytes).

### `IndexRow.Source`

Empty in an outbox row staged before migration 000014; CompleteOutbox reads that as tokevo.

### `IndexRow.UploadedAt`

UploadedAt is when the record's row was written; set on rows read back.

### `Built`

Built is a record ready for the outbox.

### `Built.Payload`

Payload is the gzip'd envelope JSON.

### `Built.Sidecar`

Sidecar is the gzip'd JSON of the blocks and blobs the record references (nil when it references none).

### `Sidecar`

Sidecar is what Built.Sidecar decodes to.

### `SidecarBlob`

SidecarBlob is one hoisted media object.

### `ObjectKey`

ObjectKey is the org-first, Hive-partitioned key of a record.

### `BlockKey`

BlockKey is where a prompt block lives in its organization's bucket.

### `BlobKey`

BlobKey is where a hoisted image or document lives.

### `ManifestKey`

ManifestKey is where a session's manifest lives.

### `Build`

Build turns an event into its stored form: reassemble, redact, split into blocks, hoist media, gzip. prefix is the destination's key prefix, bucket its name (both for the index row).

- `if full && (settings.RawSSE || asm.Error != "") && ev.ResponseSSE && len(ev.Response) > 0 {`: Nothing lost when the folder did not understand the stream: the raw text is kept for this record even when raw_sse is off.
- `requestHash := ev.Request`: The hash is over the body as redacted (when redaction is on): a digest of the raw bytes would let anyone holding the record confirm a guessed secret. It identifies the stored request, not the wire bytes.

### `firstUserText`

firstUserText finds the first user turn's text, for the search preview.

### `injectedContext`

injectedContext reports a user text block a coding agent adds around the person's prompt (Claude Code's \<system-reminder> blocks and its environment preamble), which must not become the search preview or session title.

### `Gunzip`

Gunzip decodes a stored object. Objects are written gzipped, but a proxy in front of an organization's bucket can hand back the decoded bytes: Cloudflare in front of an S3-compatible origin decompresses a Content-Encoding: gzip body for a client that does not accept gzip, which is what the AWS SDK declares on every GetObject. Bytes that are not a gzip member are therefore taken as the already-decoded object rather than rejected.

### `IsGzip`

IsGzip reports whether b starts with the gzip magic number.

## redact.go

### `secretShapes`

secretShapes are the credential shapes agents most often paste into tool results. Best-effort by design (docs §9): the redactor runs before block hashing and before any export, so a secret never survives into a shared block or a dataset. Order matters — the PEM block first, then the specific token formats before the generic ones.

### `RedactorVersion`

RedactorVersion is recorded on every record the redactor ran over.

### `RedactString`

RedactString replaces every secret shape in s with [REDACTED:\<kind>] and returns the count.

### `RedactValue`

RedactValue walks a decoded JSON value and redacts every string leaf in place, except the opaque provider bytes that must round-trip unchanged: the signature of a thinking block and the data of a redacted_thinking block. Those keys are skipped ONLY on those block types — a "signature" or "data" field anywhere else (a tool input, say) is redacted like any other string.

## retention.go

### `Retention`

Retention deletes index rows AND their objects past expires_at, prompt blocks no record has touched within the organization's retention, and sessions (with their manifest) that have no record left. It runs on every replica; each batch is small and idempotent. Objects go first: a row whose object delete failed stays for the next sweep.

### `NewRetention`

NewRetention builds the sweep.

### `sweepPages`

sweepPages bounds one retention pass per kind. Pages walk a keyset, so a row kept after a failed object delete never hides the rows behind it.

### `Retention.Sweep`

Sweep runs one retention pass; it returns records and blocks deleted. A row is removed only once its object is gone (deleted, or already absent); a failed delete keeps the row so the next pass retries it.

### `storeCache`

storeCache memoises StoreFor within one batch, and gives up on a store after maxConsecutiveDeleteFailures failed deletes in a row: an unreachable bucket then costs a few timeouts per batch rather than one per row, while a single undeletable object does not hold back the rest.

### `storeCache.delete`

delete deletes one object through the cached store and tracks the store's consecutive failures.

### `deleteObject`

deleteObject deletes one object; an object that is already absent counts as deleted.

### `Service.deleteRecordObjects`

deleteRecordObjects deletes each row's object and returns the execution ids whose object is gone, plus how many could not be deleted.

## rules.go

Which calls are recorded ([ADR-0040](../../../../../../../adr/0040-capture-rules-only-record-less.md)).

### `Scope`

The filter of a rule, of the Langfuse sync and of an export. `Scope.Matches` decides in the request path and `scopeSQL` in capturerepo decides in the database; `TestThePreviewDecidesLikeTheRequestPathPostgres` keeps the two the same.

### `sampled`

The hash is also written in SQL, in `PreviewRules`. Both take the first four bytes of the SHA-256 of the session.

### `Service.StorageOf`

- `out.UsedBytes/storageNearPercent >= limit/100`: divides before it compares, so a very large limit does not overflow.

### `Service.measureStorage`

Runs outside the writer, because a sum over many records must not hold up the queue. The figure is kept in the settings row, so every replica uses the same one and a restart does not forget it.

## selfexport.go

A member's own export (scope self): every member of an organization whose administrators switched member_self_export on may export the requests they sent themselves, with the same formats and filters as an administrator. The subject is the caller, set here and never read from a request body; the exporter then reads only that user's records, so another person's steps in a shared session are never written.

### `ErrSelfExportDisabled`

ErrSelfExportDisabled: the organization does not let members export their own data (feature off, mode not full, or the switch off).

### `ErrExportInProgress`

ErrExportInProgress: the member already has an export queued or running.

### `ErrNotMember`

ErrNotMember: the caller is not (or no longer) a member of the organization their credential names.

### `MemberChecker`

MemberChecker answers whether a user is a live member of an organization. The self routes are authenticated but carry no permission check at the gateway, so core confirms the membership itself; a repository without it refuses every self request (fails closed).

### `Service.requireMember`

requireMember fails closed unless userID is a live member of orgID.

### `MaxActiveSelfExports`

MaxActiveSelfExports is how many queued-or-running exports one member may hold at a time.

### `SelfCounts`

SelfCounts is what one member has recorded in a window.

### `SelfSummary`

SelfSummary is the member-facing state of data capture in the caller's active organization.

### `SelfSummary.Enabled`

Enabled: the organization's data_capture feature is on.

### `SelfSummary.Mode`

Mode is what is recorded (off, metadata_only, full).

### `SelfSummary.MemberExport`

MemberExport: the administrators allow members' own exports.

### `SelfSummary.CanExport`

CanExport: MemberExport and mode full — what the Export button needs.

### `subjectOf`

subjectOf is the stored form of a member's user id.

### `Service.selfExportAllowed`

selfExportAllowed reports whether members may export their own data now.

### `selfRequest`

selfRequest validates a member's export request and pins it to the caller. user_ids may only name the caller, and annotations (session summaries that can describe other people's steps) are an administrator's option.

### `Service.requireOwnSessions`

requireOwnSessions refuses session_keys naming a session the caller wrote no record in.

### `Service.SelfSummary`

SelfSummary returns the caller's view of capture in their organization: whether it records, whether they may export, and their own counts.

### `Service.PreviewSelfExport`

PreviewSelfExport counts what the caller's own export would select.

### `Service.CreateSelfExport`

CreateSelfExport queues the caller's own export.

### `Service.SelfExports`

SelfExports lists the caller's own exports. It answers even when the switch is off, so a member still sees and downloads what they exported.

### `Service.SelfExportWithLinks`

SelfExportWithLinks returns one of the caller's own exports with download links. Anything else — another member's export, an administrator's — is not found, never forbidden, so ids do not confirm what exists.

### `Service.selfExport`

selfExport loads one of the caller's own exports; anything else is not found.

### `Service.selfExportStillAllowed`

selfExportStillAllowed re-checks, when the worker picks a member's own export up, what CreateSelfExport checked when it was queued: the subject is still a member and the organization still lets members export in full mode. An administrator who switches member exports off, lowers the mode or removes the member stops the queued export instead of letting it write.

### `ownSession`

ownSession limits a session's facts to the subject's own records. shared says, from live records, whether anyone else wrote to the session. A session wholly theirs keeps its folded row (its totals recomputed when the fold has not caught up); one another person also wrote to loses its title (the first prompt, maybe someone else's) and its labels, reward and note (judgements of the whole session, other people's steps included), and its totals and window are recomputed from the subject's records.

### `exportScope`

exportScope is the scope an export row reports (rows written before the column existed are the organization's).

## service.go

### `Config`

Config bounds the pipeline. Every field has a safe default (withDefaults).

### `Config.QueueSize`

QueueSize is the Stage 0 channel; a full channel drops and counts.

### `Config.BatchRows`

BatchRows / FlushInterval bound the Stage 1 micro-batch.

### `Config.MaxResponseBytes`

MaxResponseBytes is how much of a response a capturing forward keeps.

### `Config.MemoryBudgetBytes`

MemoryBudgetBytes bounds the response buffers held per replica.

### `Config.PreviewBytes`

PreviewBytes is what a request keeps when the budget is exhausted.

### `Config.OutboxMaxBytes`

OutboxMaxBytes stops Stage 1 inserting above it (counted drops).

### `Config.PolicyTTL`

PolicyTTL is how long a per-org decision is cached.

### `Config.UploadWorkers`

UploadWorkers, UploadInterval, MaxAttempts drive Stage 2.

### `Config.PlatformQuotaBytes`

PlatformQuotaBytes is informational (shown in the console).

### `Config.DefaultRetentionDays`

DefaultRetentionDays applies when a settings row has none.

### `Config.AllowPrivateEndpoints`

AllowPrivateEndpoints admits http and loopback/private/link-local organization endpoints (CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS, local MinIO only). Off, an endpoint must be https on a public host.

### `Service`

Service is the capture pipeline: policy, Stage 0 (Enqueue) and Stage 1 (the writer goroutine). Stage 2 is Uploader.

### `Service.polGen`

polGen is bumped by Invalidate; a load that started before a bump must not write its (possibly stale) result to the caches.

### `Service.policyLoads`

policyLoads collapses concurrent cache misses of one org into a single load, so an outage costs one lookup (and one failure) per org at a time.

### `Service.destMu`

dests caches the writer's per-org destination lookups (prefix and bucket) for PolicyTTL; Invalidate clears it with the policy.

### `Service.drainDeadline`

drainDeadline bounds the shutdown drain; drainIdle is how long the queue must stay empty before the drain ends early.

### `destEntry`

destEntry is a cached destination lookup; err is a cached failure (ErrNotFound included), held for destFailTTL so a slow or missing lookup cannot stall the single writer event after event.

### `policyLoadTimeout`

policyLoadTimeout bounds a policy load. The load runs detached from the request that triggered it, so one client disconnecting cannot fail (and cache as failed) the policy of its whole organization.

### `policyEntry.dest`

- `dest     destEntry`: the destination read by the load, when hasDest

### `policyEntry.failed`

failed marks a load that errored: held for destFailTTL, it answers "do not capture" without touching the database again on every request.

### `Metrics`

Metrics are the pipeline counters (exported to Prometheus by the runtime).

### `Metrics.DroppedDestination`

DroppedDestination counts org-destination records dropped because the destination could not be resolved when the record was built.

### `Metrics.DroppedShutdown`

DroppedShutdown counts records still queued when the shutdown drain deadline passed; kept apart from DroppedFull so a short drain window is not mistaken for an undersized queue.

### `Metrics.PolicyFailures`

PolicyFailures counts policy loads that failed (requests then served without capture). Loads are collapsed per org and a failure is held for destFailTTL, so an outage adds about one per org per destFailTTL.

### `Metrics.RetentionFailures`

RetentionFailures counts object deletes (retention and purge) that failed; their index rows were kept for a retry.

### `NewService`

NewService builds the pipeline. repo nil means capture is unavailable.

### `Service.Config`

Config returns the effective configuration.

### `Service.MetricsSnapshot`

MetricsSnapshot exposes the counters.

### `Service.Available`

Available reports whether capture can run at all on this deployment.

### `Service.Decide`

Decide resolves the per-request policy for an organization. It reads a 30-second cache so the check on every inference request is a map lookup; an error resolves to "do not capture".

- `defer func() {`: singleflight re-panics on its own goroutine, out of reach of the request's recovery middleware: turn a panic into a failure.
- `return Decision{}`: This caller gave up; the shared load still completes and caches.

### `Service.loadPolicy`

- `d, err := s.repo.GetDestination(ctx, orgID)`: Only a missing row means "platform bucket". Any other failure fails the load like a settings error, so a transient error never caches a decision that sends an org's data to the platform bucket.

### `Service.storePolicy`

storePolicy caches a load's result unless Invalidate ran since the load read its generation (the result may predate the write that invalidated).

### `Service.Invalidate`

Invalidate drops an organization's cached policy (settings, destination or feature writes call it; other replicas follow within PolicyTTL).

- `s.policyLoads.Forget(fmt.Sprint(orgID))`: A request after this write starts a fresh load instead of joining one that read the database before it.

### `Service.orgDestination`

orgDestination resolves the prefix and bucket of an organization's own destination for the writer: from the cache, else one lookup bounded by destLookupTimeout. A failure is cached briefly and returned — the caller must not build a key without the organization's prefix.

### `Service.ReserveResponse`

ReserveResponse takes weight from the per-replica memory budget for one capturing forward. ok=false means the budget is exhausted: the forward keeps only PreviewBytes and the record says response.omitted.

### `Service.ReleaseResponse`

ReleaseResponse returns weight taken by ReserveResponse.

### `Service.Enqueue`

Enqueue is Stage 0: a non-blocking send. A full queue drops the event and counts it per organization, logging the first drop and every 1,000th.

### `Service.Start`

Start runs the Stage 1 writer.

### `Service.Stop`

Stop drains the queue into the outbox: it keeps reading until the queue has stayed empty for drainIdle (in-flight requests finishing after the HTTP server stopped accepting still land) or drainDeadline (5 s) passes. Safe to call more than once.

### `Service.drain`

drain reads the queue until it has been empty for drainIdle or the deadline passes, then flushes. Whatever is still queued at the deadline is counted as dropped.

- `idle.Reset(s.drainIdle)`: go >= 1.23: Reset never leaves a stale tick

### `Service.dropQueued`

dropQueued counts whatever is still queued when the drain deadline passes.

### `Service.writeBatch`

writeBatch is Stage 1: build (reassemble, redact, split, gzip) and insert.

### `Service.build`

- `s.metrics.DroppedDestination.Add(1)`: Never fall back to an unprefixed key: the record would land outside the organization's prefix (or fail upload forever).

### `Service.Settings`

Settings returns an organization's settings (defaults when never saved) and whether the feature is on.

### `Service.UpdateSettings`

UpdateSettings validates and stores settings.

### `Service.Destination`

Destination returns an organization's destination without its secret.

### `Service.SetDestination`

SetDestination encrypts the secret and stores the destination. An empty secret on an existing destination keeps the stored one.

- `if d.AccessKeyID == "" && hasExisting {`: The page shows the key id masked; an update that leaves it empty keeps the stored one, as an empty secret does.

### `Service.DeleteDestination`

DeleteDestination returns the organization to the platform bucket.

### `Service.Decrypted`

Decrypted fills SecretAccessKey from the stored ciphertext.

### `Service.VerifyDestination`

VerifyDestination writes, reads and deletes a probe object and records the outcome on the destination.

- `s.log.Warn().Err(probeErr).Uint("org", orgID).Str("code", ProbeErrorCode(probeErr)).Msg("capture destinatio...`: The organization sees only the generic message and a stable code: the raw error can quote the endpoint's hosts and response bodies.

### `probeStage`

probeStage is a raw probe failure, tagged with the step that failed. It is logged server-side and never shown to the organization.

### `ProbeError`

ProbeError is what the organization sees when the verify probe fails: a fixed message, the failing step and a stable code. It never carries the underlying error text, which can quote internal hosts or response bodies.

### `ProbeErrorCode`

ProbeErrorCode classifies a probe failure into a short, safe code: the S3 error code when the endpoint answered with one (AccessDenied, NoSuchBucket, SignatureDoesNotMatch, ...), else endpoint_blocked, timeout, decrypt or network.

### `Service.StoreFor`

StoreFor resolves the object store records of an organization live in.

### `Service.Stats`

Stats returns an organization's counters.

### `Service.RetryDeadLetters`

RetryDeadLetters re-queues an organization's dead letters.

### `Service.Repo`

Repo exposes the repository to the sibling jobs and read handlers.

### `Service.CipherAvailable`

CipherAvailable reports whether destination secrets can be stored.

## sync.go

The copy of captured calls to a Langfuse project ([ADR-0039](../../../../../../../adr/0039-captured-calls-go-to-langfuse-as-a-copy.md)).

### `SyncRequest.normalize`

The stored key is used again only for the same address and the same public key or project. Otherwise an administrator who does not know the key could have it sent to an address of their own.

### `Syncer.Connect`

Asks Langfuse for the project before anything is saved, so a wrong key is an answer to the form. Another address or project forgets which calls were sent, because that project has none of them. The project is known by the id Langfuse gives, not by its key: a new key of the same project must not send everything again, since Langfuse shows a call twice when it gets it twice.

## sync_langfuse.go

### `langfuseSpan`

The trace id is computed from the run, or from the call when there is no run, and the span id from the call. A batch that is sent twice after a crash has the same ids, so the doubles can be found.

Every attribute of the trace is on every span, since Langfuse filters by the attributes of a span.

### `syncParameters`

With figures only, a text setting is left out as well: `suffix`, for example, is part of a prompt.

### `syncInput`

Langfuse draws a list of messages as a conversation. The system prompt, which Messages and Responses keep outside the list, goes first.

## sync_run.go

### `Syncer.organization`

Takes one claim of waiting calls. What is not sent, failed or put off is given back at the end, so a stop or an outage in the middle costs no attempt and no wait for the lease.

- `if row.CostUSD == nil && ...`: the cost is written by another worker. A model without a price never gets one, so the wait ends after two minutes.

### `Syncer.deliver`

A refused batch is halved until the call that causes it is alone. An outage is returned as an error and is never held against a call.

### `Syncer.hold`

Holds the whole organization back. The next pass would meet the same outage, rate limit or key.

## uploader.go

per-destination circuit breaker

### `Uploader`

Uploader is Stage 2: it claims staged rows, writes the object and any prompt blocks the destination does not have yet, then writes the index row and deletes the outbox row in one transaction. PutObject is keyed by execution id, so a crash between the put and the commit re-puts the same bytes.

### `NewUploader`

NewUploader builds Stage 2 for a service.

### `Uploader.Start`

Start runs the upload loop.

### `Uploader.Stop`

Stop ends the loop after the in-flight pass.

### `claimLease`

claimLease is how long a claimed row is invisible to other uploaders.

### `Uploader.Pass`

Pass claims and uploads one batch; it returns how many rows it claimed.

### `Uploader.deliver`

- `err = store.Put(c, row.ObjectKey, row.Payload, "application/gzip", "")`: Stored gzipped, but never with Content-Encoding: gzip. A proxy in front of the bucket (Cloudflare in front of an S3-compatible origin) would decode such an object for a reader that does not accept gzip, and the AWS SDK declares exactly that on GetObject; the record would come back as plain JSON under a .json.gz key. application/gzip and the .gz suffix describe the object; Gunzip tolerates either form for objects written before this rule.

### `Uploader.fail`

- `u.log.Debug().Err(cause).Str("execution_id", row.ExecutionID).Uint("org", row.OrganizationID).Msg("capture ...`: last_error is shown to the organization (last_dead_letter_error), so it carries a stable code, never the raw error text, which can quote hosts or response bodies. The cause itself stays in the logs.

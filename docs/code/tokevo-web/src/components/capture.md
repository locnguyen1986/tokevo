# tokevo-web/src/components/capture

## capture-access.ts

The gate every data-capture page shares, and the error text helper.

### `useCaptureAccess`

What the active organization's capture surfaces may show the caller. Fails closed: nothing is "on" until both the feature map and the permission snapshot are in. The gateway re-authorizes every call (org.admin).

### `useOrgAdminFeatureAccess`

The same gate for any org.admin surface behind an organization feature the platform operator switches (data capture, guardrails).

## capture-conversation-model.ts

Turns a stored capture envelope into one flat, ordered list of conversation items the drawer renders: the request's system prompt and messages as the client sent them, then the reassembled response. Three request dialects (Anthropic messages, OpenAI chat completions, OpenAI Responses) and their three response shapes fold into the same item kinds, so the renderer never branches on a dialect.

Everything here is defensive: the envelope is the client's own JSON, a field may be a string where another client sends blocks, and an unknown block is shown as JSON rather than dropped. Media hoisted out of the record arrives as a `{"$tokevo_blob": <hash>, media_type, bytes}` reference.

### `ConversationItem.source`

Where it came from: the request the client sent, or the response it got.

### `ConversationItem.name`

Tool name for tool_use; the tool a tool_result answers.

### `ConversationItem.callId`

tool_use id / call id.

### `ConversationItem.turn`

1-based index of the user turn this item belongs to (request side).

### `ConversationItem.blocks`

System blocks: how many, and whether any carried cache_control.

### `Conversation.hasContent`

false in metadata_only, or when the record kept no body.

### `Conversation.responseNote`

The response's own note when it is not a message (omitted, error body).

### `prettyArgs`

Pretty JSON for arguments that arrive as a JSON string or as an object.

### `findBlob`

Finds a hoisted-media reference up to three levels deep.

### `anthropicContent`

Anthropic content (string or blocks) into items; also used for Anthropic responses.

### `chatContent`

OpenAI chat content: string, or parts [{type:text}|{type:image_url}].

### `responsesItem`

One Responses item (request `input[]` or response `output[]`).

### `isUserTurn`

- `const content = m.content;`: An Anthropic user message made only of tool results is the tool loop, not a new turn.

## capture-conversation.tsx

The record drawer's Conversation and Tools tabs. Input is the normalized conversation (capture-conversation-model.ts), so nothing here knows which dialect a record spoke. Each item is one card whose eyebrow names the role and the block kind, the way the mockup reads: "ASSISTANT · TOOL_USE · EDIT".

### `Clipped`

Long text shows its head with a toggle, so a 40K-token tool result does not freeze the drawer.

### `ConversationView`

The whole Conversation tab: request items, a divider, the response items.

## capture-destination-card.tsx

Where records land: the platform bucket (the default, quota-bound) or the organization's own S3-compatible bucket. Saving an own bucket verifies it on the server (put, head, delete of a probe object) and answers verified_at or last_error. The secret is write-only and the access key id is answered masked: the form shows neither, and an empty field on a re-save keeps the stored value.

### `DestinationCard`

- `const complete = Boolean(form.bucket.trim() && (form.access_key_id.trim() || dest?.access_key_id)) && (!nee...`: An existing destination keeps its stored key id and secret when the fields are left empty.
- `if (next === "platform" && dest) setConfirmRemove(true);`: Leaving a saved own bucket is a removal, confirmed first.

## capture-export-dialog.tsx

Export training dataset: one trajectory per session, written to the organization's destination under exports/\<id>/ with a dataset card and a manifest written last. Filters are flags; nothing is deleted. The preview line asks the server what the current choice would write, debounced.

### `ExportDefaults.sessionKeys`

Export exactly these sessions (the session page's "Export this session").

### `dayOf`

YYYY-MM-DD in local time for a date input.

### `dayBounds`

Local day bounds as RFC3339: the start of `from`, the end of `to`.

### `SURFACE`

The two export surfaces: an administrator's (org) and a member's own (self).

### `ExportDialogProps.scope`

self: the member's own requests only — no person filter, no annotations, the /v1/me/captures surface; the server pins the subject either way.

### `ExportDialogProps.onCreated`

Called with the queued export instead of opening the organization's exports list.

### `useExportPreview`

Asks for a preview 400 ms after the last change; an answer for an older choice is never shown.

## capture-exports-page.tsx

Insights → Captured data → Exports (/insights/captures/exports): the organization's export jobs, newest first. The list polls while any job is queued or running; a finished job lists its files as presigned links. Administrators see every export, including members' own (scope self), with who asked for it. The member page reuses ExportsTable for their own list.

### `ExportsTable`

The export jobs table. showRequester adds the administrator's Scope and Requested-by columns; loadFiles reads one export's presigned links from the caller's own surface.

### `ExportFileDownload`

One export file's download control: a served route is fetched with the token, an absolute presigned URL is a plain link, anything else gets no link.

### `ServedDownload`

A file the API serves itself (local capture storage): a plain link would not carry the session token, so the click fetches it and saves the blob.

## capture-gate.tsx

### `CaptureGate`

The Insights-side capture pages render only for an organization administrator of an organization whose `data_capture` feature is on; every other state says why, the way Insights does for its own switch.

## capture-labels-form.tsx

Post-hoc labels for one captured session: free labels, resolved yes/no/ unknown, a 0..1 reward, where the verdict came from and a note. Labels never delete a session; exports filter on them with flags.

### `parseReward`

"0.9" → 0.9; "" → null; anything outside 0..1 → undefined (invalid).

## capture-import-dialog.tsx

### `ImportDialog`

The form is unmounted when the dialog closes, so the key is gone from the page with it.

## capture-import.tsx

### `ImportPanel`

It asks for progress only while an import runs. The settings are read again when it ends, so the counts at the top follow.

## capture-langfuse-sync.tsx

### `ConnectForm`

"Everything" is the default because the sync is for analysis in Langfuse, and the form says what that means before the button. The key field may stay empty only while address and key are the stored ones; the server has the same rule.

## capture-model.ts

Pure helpers the data-capture surfaces share: time windows, byte and duration formatting, status tone and the row markers a table shows. No React here, so the pages and the tests read one definition.

exports: scope and members' own

### `rangeWindow`

RFC3339 bounds for a preset, rounded down to the minute so a re-render inside the same minute asks the same question (and the list does not refetch on every keystroke elsewhere on the page).

### `formatMs`

- `` if (Math.round(ms / 100) < 600) return `${(ms / 1000).toFixed(1)} s`; ``: Round first, so a figure just under a minute never reads "60.0 s" or "1m 60s".

### `clockTime`

Local wall-clock time, "10:41:07".

### `shortDateTime`

"Sep 29, 10:41" for anything older than a clock can say.

### `captureTimeFormat`

Times in a list: the clock is enough within a day, longer ranges need the date.

### `statusTone`

2xx green, 499 (client went away) and 4xx amber, 5xx red.

### `stopLabel`

What ended the request: the finish reason on success, the error class otherwise.

### `rowMarkers`

The honest-record markers: a cut stream, a clipped body, content left out.

### `normalizeTag`

Normalises a tag the way the server keys them: trimmed, lower-case, no inner spaces.

### `scopeOf`

An export's scope; servers before member exports send none, which is "org".

### `anyActive`

True while any export still needs polling.

### `selfExportBlocker`

Why "Export my data" is unavailable, or null when it is available.

## capture-notice.tsx

### `CaptureNotice`

Account → Preferences: the member-facing notice that the active organization records what is sent through Tokevo. Every member sees it (no permission needed; /v1/me/org-features is the member's own read), the same notice `tokevo launch` prints. No silent capture.

## capture-purge-dialog.tsx

Purge: deletes captured records, their objects and prompt blocks in a date range. Irreversible and audit-logged, so the range is explicit and the admin types "purge" to confirm. With a userId it deletes only that principal's records (an agent's, from its page).

### `PurgeProps.userId`

Purge only this principal's records.

### `PurgeProps.subject`

Whose records, in words (an agent's name).

### `PurgeForm`

Mounted only while the dialog is open, so every opening starts empty.

## capture-record-drawer.tsx

One captured record in a side sheet: the conversation as the client sent it and the response it got, the tools it declared, the index metadata and the raw envelope. Opening it is audit-logged by the server (GET /captures/:executionId); "Open raw JSON" is a 15-minute presigned URL.

### `metadataRows`

servedRaw: the API serves this record's raw object itself because its store cannot presign, which is the local-disk store. That is the explicit signal; the bucket name is not (an S3 bucket may be called "local").

### `RawRecordLink`

The raw record's link: a served route is fetched with the token, an absolute presigned URL opens as a plain link, any other non-empty value gets no link.

### `RawDownload`

The raw record when the API serves it itself (local capture storage): a plain link would not carry the session token, so the click fetches it and saves the JSON.

## capture-rules.tsx

### `RulesPanel`

Rules are a draft until they are saved, so that the preview can show what they do first. `effective` shows a rule as what it does now: with metadata only, a rule for full text records figures.

## capture-scope.tsx

### `ScopeFields`

Models and tags can be typed, because a model that was never used and a tag that is only planned are in no list.

## capture-session-page.tsx

One captured session (/insights/captures/sessions/\<session key>): who ran it, what it cost, the client's own telemetry (tool decisions, delivered lines and commits), a trajectory of its requests in time order — each opens in the record drawer (?record=\<execution id>) — and the labels form.

### `SessionBody`

- `const [labelled, setLabelled] = useState<SessionRow | null>(null);`: A save answers the updated row; it replaces the loaded one without a refetch.

### `stepTone`

One line per request: its time, what ended it and the searchable preview.

## capture-sessions-page.tsx

Insights → Captured data → Sessions (/insights/captures/sessions): captured records grouped by (person, client session), with their post-hoc labels. Filters live in the URL: ?tags=a,b&user=31&range=7d&q=…

## capture-settings-page.tsx

Organization settings → Data capture (/admin/organization/data-capture), for the organization's owners and administrators (org.admin). The platform operator switches the `data_capture` feature itself on in the console; here the organization chooses what is recorded, where it goes and for how long, and sees the pipeline's health. Every change is audit-logged by the server. Contract: GET/PUT /v1/admin/active-org/capture-settings and …/capture-destination[/verify].

### `CaptureSettingsPage`

- `const [patch, setPatch] = useState<{ base: CaptureOverview; value: CaptureOverview } | null>(null);`: Writes answer the new settings/destination; they patch the loaded overview in place so a toggle does not refetch the counters. Keyed by the load it patched, so a reload's answer supersedes it.
- `const change = (part: Partial<CaptureOverview>) => {`: Each write changes its own part of the newest value: two saves may overlap.

### `RecordingCard`

- `const [tags, setTags] = useState(settings.default_tags ?? []);`: Drafts; the parent remounts this card when the saved values change.

## capture-ui.tsx

Small presentational pieces the capture pages share: tag chips, the status pill, link tabs, a tag editor and a key/value list. Kept apart from the pages so each page file stays about its data.

### `LinkTabs`

Route tabs: a row of links styled like @tokevo/ui TabsList, for sibling pages that read as one surface (Settings: General | Data capture).

### `InsightsTabs`

Insights' sibling surfaces; "Captured data" only renders for admins with capture on.

### `TagInput`

Chips plus a free-text input: Enter or comma adds, Backspace on an empty input removes the last. The value is the list; the draft stays local.

### `KeyValueList`

A labelled key/value grid (the drawer's Metadata tab, the session meta).

### `Choice`

A radio card: title and one line of explanation (capture mode, destination, export format).

## captures-page.tsx

Insights → Captured data: every recorded request of the active organization, newest first, filtered in the URL so a narrowed view is a link:

```text
/insights/captures?q=gripper&tags=task:pick,exp-42&user=31&model=claude-opus-5-5&client=claude-code&status=error&range=7d
/insights/captures?record=<execution id>      — the record drawer open
```

Search is Postgres full-text over the first user turn and the last assistant text. Opening a record is audit-logged by the server.

### `CapturesBody`

- `const summary = list.extra;`: The summary covers the whole filter, so only the first page's is kept.
- `const facets = useLoaded(() => captureService.facets(), [orgId]);`: Model and client options: every value in the window (the facets route), plus anything on screen and the current choice.

### `SearchBox`

The full-text box; remounted when the URL's q changes, so back/forward resets the draft.

## my-captured-data-page.tsx

Account → Captured data (/account/captured-data): what the active organization recorded from the signed-in member's own requests, and the member's own exports when its administrators allow them (member_self_export). Every member sees it while `data_capture` is on; no permission is needed because /v1/me/captures only ever answers about the caller. The route keys this page on user:organization, so a switch drops every answer for the previous organization.

## use-cursor-list.ts

Cursor pagination for the capture lists: the first page loads whenever the query key changes, "Load more" appends the next page, and an answer for a key that is no longer current is dropped (a filter change mid-flight never splices two queries' rows together).

### `useCursorList`

- `const [state, setState] = useState<{ key: string | null; nonce: number; rows: T[]; next: string | null; ext...`: The state carries the key and attempt it answers; a first page is "loading" exactly while those differ from the current ones, so the effect never has to set state before its fetch resolves.
- `const snapshot = useRef(state);`: The latest state, read by loadMore without re-creating it every render (and without starting a fetch inside a state updater).

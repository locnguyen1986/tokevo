# tokevo-services/services/core/internal/handlers/content/captureadmin

## browse.go

The browse surface: search, record detail, sessions, labels and exports. Every read of captured content is audit-logged (who opened what); lists are logged by filter.

### `splitKeys`

splitKeys splits a comma-separated list of opaque keys, keeping case (a session key is a client-chosen id, not a tag).

### `parseTime`

parseTime reads an optional time query parameter: absent is the zero time, present must be RFC3339 (fractional seconds allowed, as the web's toISOString sends) or a bare UTC date.

### `parseRange`

parseRange reads the from/to query pair.

### `badRange`

badRange answers a malformed from/to with 400; it reports whether it did.

### `previewRequestFrom`

previewRequestFrom reads the export preview's query parameters: the same selection a CreateExport body carries, session_keys included.

### `Handler.List`

List searches captured records.

### `Handler.Detail`

Detail returns one record with its stored object rehydrated.

### `Handler.Session`

Session returns one trajectory with its records.

### `Handler.SetLabels`

SetLabels stores post-hoc labels on a session.

### `Handler.CreateExport`

CreateExport queues a training-data export.

### `Handler.Export`

Export returns one export with download links.

- `links := 0`: Download links open the exported content: audited like a record read.

### `Handler.PreviewExport`

PreviewExport counts what an export would select.

### `Handler.Facets`

Facets lists the filter values available in a window.

## download.go

Served downloads. A store that cannot presign (local disk on a single-host deployment) leaves export and raw-record links to these routes, which sit under the same policies as the reads that list them: the organization export routes are org.admin, the self route is the caller's own export only. Links are relative to the API base ("v1/…"); the browser fetches them with its bearer token, so they are never usable on their own.

### `fileLink`

fileLink builds base/\<exportId>/files/\<name>, escaping each segment; a file name may contain "/" (data/part-00000.jsonl.gz), which the \*fileName route parameter takes whole.

### `serveLinks`

serveLinks points every file the store could not presign at a served route.

### `fileNameParam`

fileNameParam is the \*fileName catch-all without its leading slash.

### `headBytes`

headBytes is how much of a download is read before the status is committed: a source that fails within it gets an error response instead.

### `readHead`

readHead fills buf from r, stopping early only on an error (io.EOF when the source ended).

### `writeAttachment`

writeAttachment streams d as a download, closing it. The disposition is built by mime.FormatMediaType (quoting, RFC 2231 for anything non-ASCII), never by concatenation, so a file name cannot inject a header; only the base name is offered. Content-Length is the object's size when the store knows it.

A source failure must never look like a complete file. Within the first headBytes nothing is committed yet, so it gets an error response; after that the status is on the wire, so the transfer must be aborted: the result says so (aborted), and the caller, after auditing the outcome, panics with http.ErrAbortHandler so net/http drops the connection (no terminating chunk, or short of Content-Length) and the client sees a failed transfer. No recovery middleware on core's engine catches that panic.

The result is the download's real outcome for the audit log: the status sent and the error that ended it (nil for a complete transfer).

- `err, done = fmt.Errorf("stored object ended at %d of %d bytes: %w", n, d.Size, io.ErrUnexpectedEOF), false`: The source ended before (or past) its known length: nothing is committed yet, so this is an error response, not a short file.
- `_ = c.Error(err)`: the cause stays server-side: it may name local paths
- `err = fmt.Errorf("stored object ended at %d of %d bytes: %w", int64(n)+copied, d.Size, io.ErrUnexpectedEOF)`: An ordinary EOF short of the known length is not a complete file.

### `Handler.serveDownload`

serveDownload streams d, then audits the real outcome: a complete transfer, a failure before anything was committed (an error response), or a transfer aborted after the headers (outcome "aborted"; the connection is then dropped by panicking with http.ErrAbortHandler, after the entry is written).

### `exportContentType`

exportContentType is the type for an export file. Everything but plain JSON and the dataset card downloads as bytes.

### `Handler.ExportFile`

ExportFile is GET /v1/admin/active-org/captures/exports/:exportId/files/\*fileName: one file of a finished export, served only when the store cannot presign (a presigning store's file is not found here: its links go to the bucket).

### `Handler.SelfExportFile`

SelfExportFile is GET /v1/me/captures/exports/:exportId/files/\*fileName: one file of the caller's own finished export.

### `Handler.RecordRaw`

RecordRaw is GET /v1/admin/active-org/captures/records/:executionId/raw: one record's stored JSON, served when the store cannot presign. Audited like a record read.

## handler.go

Package captureadmin is the HTTP surface of data capture's controls: an organization's admins read and change what is recorded and where it goes (/v1/admin/active-org/capture-\*), and platform admins see the same settings and counts per organization (/v1/admin/organizations/:id/capture). Every write is audit-logged; a destination secret goes in and never comes out.

### `Handler`

Handler serves the capture control routes.

### `Handler.observe`

observe, when set (tests), sees every audit entry the handler writes.

### `NewHandler`

NewHandler wires the handler; audit may be nil.

### `Handler.Service`

Service exposes the capture service to sibling handlers.

### `fail`

- `_ = c.Error(err)`: The detail (sizes, names) stays server-side.
- `_ = c.Error(err)`: Database and object storage errors carry hosts, buckets and queries.

### `Handler.GetSettings`

GetSettings returns the active organization's capture settings, destination (without its secret) and counters.

### `Handler.UpdateSettings`

UpdateSettings changes the active organization's settings (partial).

### `Handler.SetDestination`

SetDestination stores the active organization's own bucket and verifies it.

- `if verified, verr := h.svc.VerifyDestination(c.Request.Context(), org); verr == nil || verified.Bucket != "" {`: Verify immediately so the page shows the outcome of the save.

### `Handler.DeleteDestination`

DeleteDestination returns the organization to the platform bucket.

### `Handler.VerifyDestination`

VerifyDestination runs the put/get/delete probe again.

- `c.JSON(http.StatusOK, gin.H{"data": toDestinationDTO(d), "ok": false, "error": probe.Error(), "error_code":...`: The probe error is generic by construction (no hosts, no bodies); the service logged the cause.

### `Handler.RetryDeadLetters`

RetryDeadLetters re-queues the organization's dead-lettered records.

### `purgeRequest.UserID`

UserID narrows the purge to one principal's records: a person, or the backing principal of an agent (its principal_user_id). Empty = everyone.

### `Handler.Purge`

Purge deletes captured records and their objects in a date range. A record whose object could not be deleted keeps its index row; the answer is then 502 with purge_incomplete and both counts, and repeating the purge retries exactly those records.

### `Handler.PlatformGet`

PlatformGet is the console's view of one organization: settings, where the data goes and counts. Never a record body.

### `Handler.PlatformUpdateSettings`

PlatformUpdateSettings lets a platform admin set an organization's mode and retention (the organization's admins can change them afterwards).

## imports.go

### `failImport`

A refusal by Langfuse is a 422 with a code, never Langfuse's own 401 or 429: the web client treats those as its own session and rate limit.

### `auditedAddress`

The audit entry has the address and the range, not the request body. An address that cannot be read is left out, since it could hold a password.

## self.go

The member surface (/v1/me/captures/\*): any member of the active organization exports the requests they sent themselves, when the organization's administrators allow it (member_self_export). The subject is always the authenticated caller; a body naming anyone else is refused. The gateway pins the organization to the caller's own and admits management- class keys only; this file re-checks both, and the service confirms the live membership, because these routes carry no RBAC permission.

### `selfCaller`

selfCaller resolves the caller of a self route: a person (session, or a personal management key), never an agent key or a service principal, in their active organization. It answers 403 and reports false otherwise.

- `switch p.Type {`: An allow-list, not a deny-list: these routes carry no RBAC permission, so only a person (session) or a person's key is admitted; a service, an unknown principal and any type added later are refused.
- `if (p.Type == contract.PrincipalAPIKey || p.APIKeyID != "") && p.KeyClass != contract.KeyClassManagement {`: Captured prompts are management-plane data: an inference key never reads them, even its owner's own.

### `Handler.SelfSummary`

SelfSummary is GET /v1/me/captures/summary: whether the active organization records, whether the caller may export, and the caller's own counts.

### `Handler.SelfPreviewExport`

SelfPreviewExport is GET /v1/me/captures/exports/preview.

### `Handler.SelfCreateExport`

SelfCreateExport is POST /v1/me/captures/exports.

### `Handler.SelfExports`

SelfExports is GET /v1/me/captures/exports: the caller's own exports.

### `Handler.SelfExport`

SelfExport is GET /v1/me/captures/exports/:exportId: one of the caller's own exports with download links; anything else is 404.

## sync.go

### `Handler.LangfuseSync`

Answers `data: null` when nothing is connected, since that is a normal state of the settings page and not an error.

## rules.go

### `ruleTags`

Tags are brought into the form of the request header here, since a rule with `Research` would never match the stored `research`.

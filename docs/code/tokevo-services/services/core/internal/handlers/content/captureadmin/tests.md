# tokevo-services/services/core/internal/handlers/content/captureadmin: tests

## browse_test.go

### `TestParseTimeFormats`

- `for _, v := range []string{"2026-09-01T00:00:00.000Z", "2026-09-01T00:00:00Z", "2026-09-01T07:00:00+07:00"} {`: What the web sends: Date.prototype.toISOString, and RFC3339 from JSON.

### `TestPreviewRequestReadsSessionKeys`

The preview reads the same selection the create-export body carries, session_keys included (case kept: a session key is an opaque client id).

## download_stream_test.go

### `failingReader`

failingReader yields good bytes and then fails, like a disk read error.

### `brokenStore`

brokenStore opens objects through readers that fail after their bytes.

### `brokenStore.Open`

- `return io.NopCloser(&failingReader{bytes.NewReader(b)}), int64(2 * len(b)), nil`: The export part claims twice its readable length.

### `streamServer`

streamServer serves the three download routes over a real HTTP server.

### `auditLog`

auditLog collects the handler's audit entries (written from server goroutines).

### `streamServerAudited`

- `ex := repo.exports[1]["cex_a"]`: The export recorded the length the broken reader declares, so the size check passes and the failure happens mid-stream.
- `e := gin.New()`: like core's engine: no recovery middleware

### `fetch`

fetch returns the status, the body read so far and the read error; the response itself never escapes, so its body is always closed here.

### `TestServedDownloadFailuresAreNeverComplete`

- `big := make([]byte, 512<<10)`: incompressible, well past headBytes
- `status, body, err := fetch(t, srv.URL+"/records/exec_1/raw")`: A truncated gzip record fails after the status is committed: the transfer is cut, never a clean 200.
- `status, body, err = fetch(t, srv.URL+"/exports/cex_a/files/data/part-00000.jsonl.gz")`: An export part whose read fails mid-way is cut short as well.
- `status, body, err = fetch(t, srv.URL+"/records/exec_small/raw")`: A failure before anything is committed is an error response.

### `TestDownloadAuditRecordsRealOutcome`

- `e = one("/records/exec_small/raw")`: A failure before anything was committed.
- `for _, url := range []string{"/records/exec_1/raw", "/exports/cex_a/files/data/part-00000.jsonl.gz"} {`: Transfers aborted after the headers: audited, then the connection drops.
- `e = one("/exports/cex_a/files/nope.json")`: A refused open is audited once, with its error status.

### `shortStore`

shortStore declares a length its reader does not reach: the reader ends in an ordinary EOF.

### `TestShortEOFIsNeverComplete`

- `files[0].Bytes = int64(len(big) + 100)`: the length the store declares
- `status, _, err := fetch(t, srv.URL+"/exports/cex_a/files/manifest.json")`: Short within the buffered head: an error response, audited failed.
- `status, _, err = fetch(t, srv.URL+"/exports/cex_a/files/data/part-00000.jsonl.gz")`: Short after the headers: the transfer is cut, audited aborted.

## download_test.go

### `localLikeStore`

localLikeStore is a store that cannot presign, as local disk.

### `downloadRepo`

downloadRepo holds exports and records per organization.

### `TestExportFileServesOnlyListedNames`

- `require.Equal(t, http.StatusNotFound, get(h.ExportFile, admin1, fileParams("cex_q", "manifest.json")).Code)`: Not finished: no files yet.
- `require.Equal(t, http.StatusNotFound, get(h.ExportFile, contract.Principal{ID: 1, OrgID: 2, Type: contract....`: Another organization's export is not found from org 2.

### `TestSelfExportFileIsTheCallersOwnOnly`

- `require.Equal(t, http.StatusNotFound, get(h.SelfExportFile, contract.Principal{ID: 43, OrgID: 1, Type: cont...`: Another member, and an administrator's org export, are not found.
- `require.Equal(t, http.StatusForbidden, get(h.SelfExportFile, contract.Principal{ID: 44, OrgID: 1, Type: con...`: A non-member is refused.

### `presignStore`

presignStore can presign (an S3 bucket): its files are never served by core.

### `openerStore`

openerStore streams through capture.ObjectOpener; Get must not be used.

### `TestServedDownloadsStreamThroughOpener`

- `w = get(h.RecordRaw, admin1, gin.Params{{Key: "executionId", Value: "exec_1"}})`: The record is decompressed as it streams; its length is not known up front.

### `TestExportFileShorterThanRecordedIsRefused`

- `store := openerStore{&localLikeStore{objects: map[string][]byte{`: The part was recorded at 4 bytes; on disk it is now 2 and reads to an ordinary EOF.
- `w = get(h.ExportFile, admin1, fileParams("cex_a", "manifest.json"))`: A file that matches its record is served.

## handler_test.go

### `handlerRepo.RecordsInRange`

- `return nil, nil`: one page is enough for these fixtures

### `TestPurgeNarrowedToOnePrincipal`

An agent's captured data can be purged on its own: user_id narrows the purge to that principal, and anything but a numeric id is refused.

## imports_test.go

The answers and the audit entries carry no part of the key.

## self_test.go

### `TestSelfRoutesRefuseAgentsServicesAndInferenceKeys`

- `w := callAs(h.SelfExports, &contract.Principal{ID: 42, OrgID: 9, Type: contract.PrincipalUser})`: A signed-in member passes the caller check; this repository cannot confirm membership, so the service still refuses (fails closed).

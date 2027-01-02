# tokevo-services/services/core/internal/domain/content/capture: tests

## capture_test.go

### `TestSplitJoinRoundTripAndDedup`

- `req2 := map[string]any{"model": "claude-opus-5-5", "system": req["system"], "tools": req["tools"],`: The next turn resends the same prefix: only the new message is new.

### `TestApplyAgentCap`

An agent's ceiling only lowers the organization's decision, and nothing in the request can raise it back: it runs after the member header and tags.

- `require.False(t, ApplyAgentCap(Decide(false, full, false, "", true), capturecap.Inherit).Capture)`: A ceiling never turns capture on.
- `optOut := Decide(true, full, false, "off", true)`: A member's "full" never exists; a member's opt-out still applies under a cap.

## convert_test.go

### `TestEditedAssistantHistoryIsNotACompaction`

A client that resends an assistant turn different from what the model produced (thinking dropped, a tool call the model never made) is not a compaction: continuity is judged on the user side.

## export_lease_test.go

### `renewRepo`

renewRepo answers RenewExport only; the lease heartbeat calls nothing else.

### `TestExportLeaseRenewsWithTheHeldValue`

Each renewal is fenced on the value the previous one returned, and release hands back the latest lease for FinishExport to fence on.

### `TestExportLeaseLostCancelsTheRun`

A renewal that finds the lease reclaimed cancels the run.

### `TestExportLeaseRenewalErrors`

A renewal error is retried while the held lease is still in the future, and aborts the run once it has run out.

## gunzip_test.go

### `TestGunzipAcceptsStoredAndProxyDecodedBytes`

A proxy in front of an organization's bucket (Cloudflare in front of an S3-compatible origin) decodes a gzip object for a client that does not accept gzip, which the AWS SDK declares on GetObject. Both forms must read.

## import_langfuse_test.go

Each shape is checked through StepsFrom, the reader the exports use, so a mapping that only looks right in the envelope fails here.

## import_test.go

A scripted reader and an in-memory repository. `sleep` is replaced, so waits are recorded and not waited for.

## lerobot_test.go

### `TestLeRobotWriterStreamsAndRollsDataFiles`

Frames stream into data files that roll between episodes, never inside one; every episode row names the file holding it and its frame range, and info.json totals agree with what was written.

### `TestLeRobotWriterEmptyExport`

An export that selected nothing still writes one (empty) data file.

### `TestLeRobotWriterDefaultLayout`

With default thresholds a normal export stays in the one file the v3 layout names first, as the earlier single-buffer writer produced.

## review_fixes_test.go

a transient destination error never reroutes to the platform bucket

### `TestValidateEndpoint`

- `{"http://capture-minio:9000", true, true},`: The local-development flag admits http and private hosts, never userinfo or a non-http scheme.
- `{"http://cahttp://169.254.169.254pture-minio:9000", true, false},`: Verbatim what the settings form saved when a value was typed into the middle of "http://capture-minio:9000": host "cahttp", empty port and a path. Refused by the no-path/empty-port rule.

### `TestStopDrainsEventsThatArriveDuringShutdown`

- `for i := 0; i < 5; i++ {`: In-flight requests finishing after Stop was called: each gap is shorter than the idle grace, so the drain must keep reading.

### `TestPurgeKeepsRowsWhoseObjectsFailed`

- `store.failDelete = map[string]bool{}`: Repeating the purge retries exactly those.

### `reviewRepo.GetDestination`

- `time.Sleep(r.destDelay)`: the read happened; a slow answer may be stale

### `previewRepo`

previewRepo is both a Repository and a BrowseRepository answering the preview aggregate only.

### `policyRepo.GetSettings`

- `return Settings{}, err`: as a real query would on a cancelled request

### `TestCancelledCallerDoesNotFailTheOrgPolicy`

- `_ = svc.Decide(gone, 5, "", false)`: this caller may give up; the load is detached

### `TestInvalidateDuringALoadIsNotOverwrittenByIt`

- `time.Sleep(50 * time.Millisecond)`: the first load has read the org bucket
- `delete(repo.dest, 5)`: the admin removes the destination...
- `svc.Invalidate(5)`: ...and the write invalidates

### `TestBuildStoresMediaFromTheReply`

Media hoisted out of a reply is stored like media in a request.

## sync_test.go

- `TestFiguresAndCodesCarryNoTextAndNoName` looks for the words in the whole span and not in single fields, so a new attribute that carries text fails it.

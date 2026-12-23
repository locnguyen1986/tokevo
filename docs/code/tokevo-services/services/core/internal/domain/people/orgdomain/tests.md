# tokevo-services/services/core/internal/domain/people/orgdomain: tests

## service_test.go

### `TestManualChecksCannotPostponeRevocation`

- `for i := 0; i < 3; i++ {`: Checked by hand more often than the scheduled interval: the grace clock still runs, and the check past the grace revokes.

### `TestStaleRecheckDoesNotUndoAFreshVerification`

- `stale := *store.rows[d.ID]`: The re-check read the row, then a manual verification succeeded while its lookup was in flight.

### `TestRemoveAndUnverifyReleaseFromSSOFirst`

- `delete(dns.records, d.RecordName())`: Past the grace with SSO unreachable: stays verified, retried later.

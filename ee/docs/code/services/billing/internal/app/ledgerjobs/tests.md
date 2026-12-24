# ee/services/billing/internal/app/ledgerjobs: tests

## ledgerjobs_test.go

### `TestExpiryIsReportedButNotWrittenUnlessTurnedOn`

The write-off is irreversible, so with the setting off nothing may be expired while the operator can still see how much has lapsed.

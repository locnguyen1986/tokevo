# tokevo-services/services/core/internal/infra/database/repository/billing/billingsettlerepo: tests

## evidence_test.go

### `TestEvidenceRoundTripKeepsTheJoinLabels`

TestEvidenceRoundTripKeepsTheJoinLabels: durable settlement evidence is the whole SettleRequest as JSON (Remember) decoded back by decodeEvidence, so a finalizer replay settles with the Insights join labels the live request carried. Evidence written by a binary that predates the labels on UsageRow decodes with them NULL, which is the documented gap for such rows.

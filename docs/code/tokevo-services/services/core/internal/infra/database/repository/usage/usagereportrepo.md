# tokevo-services/services/core/internal/infra/database/repository/usage/usagereportrepo

## data.go

Every usage read below is confined to one organization and one half-open month on the raw fact table, which the monthly token_usage partitions prune to a single partition.

### `Repository.Totals`

- `` err := r.conn(ctx).Raw(` ``: Active members are people: an organization's agents are counted apart, since the roster they are compared with has no agents.

### `Repository.Sessions`

- `var row struct {`: Scanned flat: gorm reads the Clients slice as a relation and refuses it.

## store.go

Package usagereportrepo persists monthly usage reports and reads the month of usage they are built from (domain/usage/usagereport).

### `Repository`

Repository implements usagereport.Store and usagereport.DataReader.

### `NewRepository`

NewRepository wires the repository.

### `reportRow`

reportRow is one org_usage_reports row.

### `listColumnsOf`

listColumnsOf is listColumns qualified by a table alias, for statements (UPDATE ... FROM) where a bare column name would be ambiguous.

### `scheduledIndex`

scheduledIndex admits one scheduled report per organization and month, in any state, so overlapping schedulers queue a month once.

### `Repository.Create`

Create inserts a queued report. The partial unique index admits one queued or running full-month report per organization and month; a scheduled report also takes its month's schedule_month slot, which admits one scheduled report per organization and month whatever its state. Either clash is ErrExists; a reused id is not.

### `maxErrorBytes`

maxErrorBytes bounds a stored error or notify_error.

### `boundedText`

boundedText makes msg storable in a text column: invalid UTF-8 and NUL bytes (both refused by PostgreSQL, SQLSTATE 22021) are replaced, and the result is cut to at most max bytes on a rune boundary.

### `AbandonedError`

AbandonedError is the stored error of a report whose every build attempt ended without a result (the worker stopped, or its lease ran out first).

### `Repository.Claim`

Claim leases the oldest queued report, or one whose worker's lease ran out, and counts the attempt in the same statement. A row that already used maxAttempts is failed here instead of leased: the lease is cleared (no late Finish or Fail of an earlier holder matches it any more), finished_at is now, and the one-per-month slot of the schema frees as with any failure; a scheduled report keeps its schedule slot, so the month is not rescheduled.

- `` err := r.conn(ctx).Raw(` ``: exhausted is the row as it was before this claim: its attempts are used up.

### `Repository.ClaimNotification`

ClaimNotification leases one announcement attempt. The UPDATE re-checks every PendingNotifications condition on the row it locks, so of two replicas that read the same pending list only one claims each attempt; a live lease (notify_lease_until at or after now) is refused.

- `var rows []struct {`: The delivery set comes back as JSON text: gorm cannot scan a bare text[] into a struct field.

### `Repository.MarkNotified`

MarkNotified records a claimed attempt's outcome and releases the lease, fenced on the lease the worker holds. Delivery keys merge into the stored set.

### `recipientRoles`

recipientRoles are the roles holding org.admin in the fixed role catalog.

## mail.go

The rows behind the two emails an organization can turn on. `mailTables` names the table and the setting of each, and holds the only text put into the SQL.

### `Repository.SetMailSetting`

Writes only its own column, so it cannot undo a change of the monthly settings or of the other email.

### `Repository.ClaimMail`

Checks the switch again, so turning the email off also stops one that is waiting. Dates travel as text, so the session's time zone cannot move them.

### `Repository.FinishMail`

After a failure `lease_until` holds the time of the next try instead of a lease.

## weekly.go

### `Repository.QueueWeekly`

Only organizations that used something in the week: an email about nothing is noise.

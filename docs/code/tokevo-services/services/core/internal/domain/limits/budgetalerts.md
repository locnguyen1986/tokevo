# tokevo-services/services/core/internal/domain/limits/budgetalerts

## service.go

Package budgetalerts delivers budget threshold alerts.

Settlement decides that a budget crossed a threshold and, in the same transaction, writes a budget_events row and a notification_outbox row (usagelimitsrepo). This package drains that outbox: it resolves who should hear about the event, renders one message, sends it through each configured channel — email today — and records every attempt in notification_deliveries, the delivery log the budget page shows. With no mail transport configured the attempt is recorded as skipped, so the log still says what happened.

### `StatusSent`

Delivery statuses written to notification_deliveries.

### `ChannelEmail`

ChannelEmail is the one channel today.

### `MaxAttempts`

MaxAttempts bounds retries of an outbox row whose sends keep failing.

### `leaseDuration`

leaseDuration is how long a claimed row stays hidden from other dispatchers. The dispatcher renews it before each send, so it only has to outlast one SMTP attempt (10 s), not a whole batch.

### `Pending`

Pending is one claimed outbox row with everything a message needs.

### `Pending.LeaseUntil`

LeaseUntil is the lease this dispatcher holds on the row: the next_attempt_at it set. Renew compares against it, so a dispatcher whose lease lapsed and was taken over finds out instead of sending again.

### `Pending.ScopeName`

ScopeName is the organization, team or member the budget belongs to.

### `Recipient`

Recipient is one address to notify, and why.

### `Recipient.Reason`

Reason is "manager" (manages the organization's budgets) or "member" (subject to the budget).

### `Delivery`

Delivery is one attempt to reach one recipient.

### `EventView`

EventView is an event with its delivery log, for the budget page.

### `Repository`

Repository is the persistence the dispatcher needs.

### `Repository.ClaimDue`

ClaimDue leases up to limit due outbox rows until leaseUntil, so two dispatchers never work the same row.

### `Repository.Renew`

Renew extends the lease on a row from held to until, and reports false when the row is no longer held at held: another dispatcher claimed it after the lease lapsed, or it is no longer pending.

### `Repository.Recipients`

Recipients lists who should hear about p, excluding addresses a previous attempt already reached.

### `Message`

Message is one rendered email.

### `Mailer`

Mailer sends one message. A nil Mailer means email is not configured.

### `Service.EmailConfigured`

EmailConfigured reports whether alerts will actually be emailed.

### `Service.ListEvents`

ListEvents returns a budget's recent events with their delivery logs.

### `Service.DispatchOnce`

DispatchOnce delivers the due outbox rows and reports how many it handled.

### `Service.deliver`

- `giveUpOrRetry := func(cause error) error {`: giveUpOrRetry reschedules the row, or closes it as failed once it has used its attempts, whichever step failed.
- `hold := func() (bool, error) {`: A row late in the batch may have waited out its lease behind the rows before it, and a send can be slow; so the lease is renewed before the recipients are read and before every send. Once another dispatcher holds the row, this one stops: it neither sends nor reschedules.
- `if err := s.repo.RecordDeliveries(ctx, p.OutboxID, []Delivery{{`: Nobody to tell — a platform or legacy global budget has no organization, or the organization has no budget managers. Say so in the delivery log rather than closing the row with an empty one.
- `if err := s.repo.RecordDeliveries(ctx, p.OutboxID, []Delivery{d}); err != nil {`: Each attempt is recorded as soon as it is made, so an address that was reached is known as reached even if a later write fails: the retry that follows skips it rather than emailing it again.
- `s.log.Info().Err(lastErr).Int64("outbox_id", p.OutboxID).Int("failed", failed).Int("attempt", attempts).Msg...`: Some recipients failed: the expected retry path, not a dispatcher failure. The row comes back for the addresses not yet reached.

### `leaseFrom`

leaseFrom is a lease ending leaseDuration after now, at the microsecond precision Postgres stores, so Renew's equality check matches the stored value.

### `Backoff`

Backoff is 1, 2, 4, 8 … minutes, capped at an hour.

### `Render`

Render is the alert email. It is plain text: an alert is read on a phone, and nothing in it needs formatting.

### `PeriodLabel`

PeriodLabel describes a budget's period in words.

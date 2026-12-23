# tokevo-services/services/core/internal/domain/limits/budgetalerts: tests

## service_test.go

### `fakeRepo.renewals`

renewals counts Renew calls; lostAfter, when > 0, makes the renewal with that number (and every later one) find the lease taken over.

### `TestDispatchRenewsTheLeaseBeforeEverySend`

- `if repo.renewals != 3 || len(mailer.sent) != 2 || repo.completed[1] != "delivered" {`: Once before reading the recipients, then once per send.

### `TestDispatchLeavesARowItNoLongerHolds`

- `if len(mailer.sent) != 0 || len(repo.recorded) != 0 || len(repo.completed) != 0 || len(repo.retried) != 0 {`: The lease lapsed while earlier rows were delivered and another dispatcher claimed it: this one sends nothing and does not reschedule.

### `TestDispatchStopsMidRowWhenTheLeaseIsTakenOver`

- `repo := &fakeRepo{pending: []Pending{pending()}, recipients: []Recipient{{Email: "a@corp.test"}, {Email: "b...`: Renewal 1 (recipients) and 2 (first send) hold; 3 (second send) finds the row claimed by another dispatcher.
- `if len(repo.recorded) != 1 || repo.recorded[0].Status != StatusSent || len(repo.completed) != 0 || len(repo...`: The one send is recorded, so the new holder skips a@ and reaches b@, c@.

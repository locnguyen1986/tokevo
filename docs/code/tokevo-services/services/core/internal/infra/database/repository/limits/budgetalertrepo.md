# tokevo-services/services/core/internal/infra/database/repository/limits/budgetalertrepo

## repository.go

Package budgetalertrepo is the Postgres side of budget alert delivery: the notification outbox, its delivery log and recipient resolution.

### `maxMemberRecipients`

maxMemberRecipients caps how many members of a shared team budget are emailed; the organization's budget managers are always included.

### `managerRoles`

managerRoles hold org.usage_limits.manage in the fixed role catalog.

### `Repository.ClaimDue`

- `` err := r.conn(ctx).Raw(` ``: Leasing by moving next_attempt_at forward makes the claim one statement: a second dispatcher's SKIP LOCKED scan cannot see a row this one took, and a dispatcher that dies mid-delivery releases it when the lease ends.
- `attempts := row.Attempts + 1`: One row that cannot be loaded must not strand the rest of the leased batch: it is rescheduled (or closed once out of attempts) on its own, and the others are delivered. Both the load error and any failure to reschedule are logged, since otherwise the row would sit leased with nothing recording why.

### `activeMember`

activeMember keeps alerts to people who still have access to the organization: a disabled member keeps their row and role.

### `Repository.Recipients`

- `var members []string`: Members hear about the budget they are subject to: their own allowance, or a team pool they draw on. An organization-wide shared pool is only announced to its managers, not to the whole organization.
- `var reached []string`: A retry only reaches the addresses the earlier attempts did not.

### `Repository.Renew`

Renew moves the lease forward only while it is still the one held: the next_attempt_at this dispatcher set. A row that lapsed and was claimed again carries the other dispatcher's lease, so the update matches nothing.

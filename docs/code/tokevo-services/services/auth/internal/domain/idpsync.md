# tokevo-services/services/auth/internal/domain/idpsync

## idpsync.go

Package idpsync holds the vocabulary of the identity-provider lifecycle sync: the job that reads the directory (Keycloak) for every Tokevo user it issued and mirrors "account disabled or deleted" onto users.disabled_at.

The rules that make it safe live in the application service; this package only names the states, decisions and the run report so the store, the directory adapter and the HTTP status surface agree on them without importing each other.

### `AccountState`

AccountState is what the directory says about one account.

### `AccountUnknown`

AccountUnknown is never a basis for a change.

### `AccountEnabled`

AccountEnabled: the account exists and may sign in.

### `AccountDisabled`

AccountDisabled: the account exists and is switched off.

### `AccountMissing`

AccountMissing: the directory answered "no such account" (404).

### `ErrDirectoryUnavailable`

ErrDirectoryUnavailable marks a failure that says nothing about one account and everything about the directory: a transport error, a 5xx, a throttle or a rejected service credential. A run that sees one stops and changes nothing, so an outage can never read as "everyone was disabled".

### `SourceAdmin`

SuspensionSource values stored in users.disabled_source.

SourceAdmin is an operator's suspension. The sync never clears it.

### `SourceIdPSync`

SourceIdPSync is a suspension the sync made, and the only kind it may lift.

### `Candidate`

Candidate is one user the sync may have to act on: a live human whose identity was issued by the configured directory, either active or suspended by an earlier sync run. Operator suspensions are not candidates.

### `Action`

Action is the change a run decided for one candidate.

### `Change`

Change is one decided action with the directory evidence behind it.

### `Change.Reason`

Reason is the audit sentence for the change.

### `Outcome`

Outcome classifies a finished run.

### `OutcomeDirectoryUnavailable`

OutcomeDirectoryUnavailable: the run stopped on a directory outage and changed nothing.

### `OutcomeGuardTripped`

OutcomeGuardTripped: more suspensions were due than the guard allows; none were applied (restorations were).

### `OutcomeFailed`

OutcomeFailed: the run could not read its own candidates or was cut short; whatever it had already applied stands.

### `OutcomeSkipped`

OutcomeSkipped: another replica holds the sweep lock. Not recorded.

### `TriggerSchedule`

Trigger records why a run started.

### `Report`

Report summarizes one run. Counts are of users.

### `Report.Checked`

Checked counts candidates the directory answered for definitively.

### `Report.PlannedSuspensions`

Planned counts suspensions the directory evidence called for, whether or not the guard let them through.

### `Report.Errors`

Errors counts per-user failures (an unexpected directory answer for one account, or a failed write). They never abort the run.

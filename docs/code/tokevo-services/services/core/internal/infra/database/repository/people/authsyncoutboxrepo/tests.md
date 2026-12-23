# tokevo-services/services/core/internal/infra/database/repository/people/authsyncoutboxrepo: tests

## repository_test.go

### `openTestRepo`

openTestRepo provisions a throwaway schema on the Postgres referenced by TOKEVO_CORE_TEST_DB_DSN, AutoMigrates the outbox table into it and returns a repository bound to it. The schema is dropped on cleanup, so parallel packages and repeated runs never collide. Tests calling this are SKIPPED when the env var is unset — plain `go test ./...` needs no infrastructure.

This mirrors the auth side's TOKEVO_AUTH_TEST_DB_DSN harness deliberately rather than inventing a second convention.

Why a real database at all: SyncStateFor is a window function over the outbox history, and the thing under test is the SQL, not the Go around it. A mock asserting on a generated query string would pass for a query that returns the wrong answer, which is exactly the defect this test exists to catch.

- `db, err := gorm.Open(postgres.Open(withSearchPath(dsn, schema)), &gorm.Config{Logger: logger.Discard})`: search_path travels in the DSN rather than as a `SET` statement: the pool opens connections lazily, and a SET only binds the one session that ran it.

  Both DSN spellings pgx accepts are handled. A URL takes a query parameter; a keyword/value DSN (`host=… dbname=…`) takes a space-separated key, and appending `?search_path=` to one of those would produce a DSN that is not merely wrong but silently parsed as part of the previous value.

### `withSearchPath`

withSearchPath pins the schema in the DSN, for either spelling pgx accepts.

### `TestSyncStateForClearsRejectionAfterACorrectiveEvent`

TestSyncStateForClearsRejectionAfterACorrectiveEvent is the PP-6 oracle.

The defect: `rejected` aggregated EVERY historical identity row for the org, so one permanently-refused event made it true forever. Driver. handleProvisionedCore turns `rejected` into FAILED(auth_permanent), which means an operator who fixes the cause and retries the intent (PP-6) gets the same failure on every subsequent cycle, from a row that no longer describes reality. The org became permanently un-advanceable.

The oracle is exactly that sequence: a rejected row, then a successful corrective event for the same org and kind, leaves the org ADVANCEABLE.

"Advanceable" here means precisely what this probe decides — no undelivered row and no CURRENT refusal — and not that auth's rows carry the expected public_id, slug, owner user and owner role. SyncStateFor is a DELIVERY probe and says so; the content read-back is auth's own, on the activation path.

- `if pending, rejected := syncState(t, r, orgID); pending || rejected {`: Nothing enqueued at all: neither pending nor rejected.
- `if err := r.MarkDispatched(ctx, orgRow, "409 owner_floor"); err != nil {`: Auth permanently refuses the org identity; the membership lands cleanly.
- `corrective := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{`: PP-6: the operator fixes the cause and the corrective event succeeds.

### `TestSyncStateForStillBlocksAGenuinelyRejectedOrg`

TestSyncStateForStillBlocksAGenuinelyRejectedOrg is the other half, and the one a careless narrowing breaks: the scoping must not turn into "any success anywhere clears everything".

Two kinds carry the org's identity and they say different things. A corrective org.upsert must NOT mask a still-refused org.member.upsert — an org auth has accepted but whose OWNER GRANT it refused is precisely the half-materialized state PP-3's read-back exists to catch, and advancing it would activate a key whose payer has no owner on the auth side (an R8 owner-floor violation wearing a passed read-back).

- `later := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: orgID})`: A LATER, successful org.upsert. Newer than the refused membership row, so a "newest row overall" scoping would clear the rejection — wrongly.
- `fixed := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, User...`: Correcting the membership itself is what clears it.

### `TestSyncStateForKeepsPendingUnscopedAndIgnoresOtherOrgs`

TestSyncStateForKeepsPendingUnscopedAndIgnoresOtherOrgs pins the two properties the narrowing deliberately did NOT change.

`pending` stays "ANY undispatched identity row", not "the latest one". Scoping it would let an older undelivered row hide behind a newer delivered one, and the safe direction for pending is to over-report: it only holds the intent at PROVISIONED_CORE for another cycle.

A row awaiting a RETRY is pending, not rejected: MarkRetry writes last_error while leaving dispatched_at NULL, and reading that as a permanent refusal would fail an intent over ordinary backoff.

- `if err := r.MarkRetry(ctx, stale, "503 upstream", time.Now().Add(time.Minute)); err != nil {`: Backoff is not refusal.
- `other := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: otherOrgID})`: Another org's refusal must not leak across. The payload id is matched against both spellings, so a substring or type mismatch here would.
- `if pending, rejected := syncState(t, r, 0); pending || rejected {`: orgID 0 is not a lookup; it is "no org", and must never probe.

### `TestSyncStateForDoesNotLetOneMemberMaskAnother`

TestSyncStateForDoesNotLetOneMemberMaskAnother is the case that makes the partition key (kind, user_id) rather than kind alone.

`kind` is not the identity of a membership fact. An org has ONE identity snapshot but MANY possible membership rows, so partitioning membership by kind alone means "the latest org.member.upsert" can be about a COMPLETELY DIFFERENT USER — an ordinary admin adding someone to the org — and its success would mask the rejected OWNER grant. The org would read clean while the owner auth refused is still missing, which is an R8 owner-floor violation delivered through a passed read-back.

- `other := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, User...`: A LATER, successful membership upsert for a DIFFERENT user.
- `fixed := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, User...`: Only correcting the OWNER's own grant clears it.

### `TestSyncStateForSurvivesARetryThatLaterBecomesARejection`

TestSyncStateForSurvivesARetryThatLaterBecomesARejection.

`pending` being unscoped only DELAYS a wrong answer; it cannot substitute for scoping `rejected` correctly. Here the owner grant is retrying (pending, so the driver waits), an unrelated membership succeeds behind it, and only then does the owner grant become a permanent refusal. The moment pending clears, the rejection must still be visible — under a kind-only partition the bystander's row would be "latest" and the answer would flip to clean.

- `if err := r.MarkDispatched(ctx, ownerGrant, "422 unknown_user"); err != nil {`: The retry runs out and becomes a permanent refusal.

### `TestSyncStateForIsCorrectInsideAnAmbientTransaction`

TestSyncStateForIsCorrectInsideAnAmbientTransaction.

SyncStateFor now builds TWO gorm chains off `getDB(ctx)` — a ranked subquery and the aggregate around it — where before it built one. getDB returns the ambient transaction when the context carries one, and a gorm handle taken from a transaction does not necessarily clone on chain the way a root handle does. If it did not, the subquery's `Model`/`Where` clauses would leak into the outer statement and the probe would answer about the wrong rows.

So the transaction case is asserted rather than assumed, and asserted against a state whose two answers DIFFER (one org refused, one clean) — an accidental clause leak that made both queries identical would otherwise still look right.

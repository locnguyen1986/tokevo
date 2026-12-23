# ee/services/billing/internal/infrastructure/database: tests

## baseline_test.go

### `TestFreshInstallAppliesTheBaselineOnce`

TestFreshInstallAppliesTheBaselineOnce pins the fresh-install contract of the squashed baseline: a clean schema is migrated by RunMigrations alone, the ledger records the baseline, the launch fee schedule is seeded, readiness passes, and a second run is a no-op that neither fails nor re-seeds.

- `var n int`: The one seed a fresh install needs: without a fee schedule no deposit can be quoted.
- `for _, table := range []string{"wallets", "credit_grants", "ledger_effects", "deposits", "refund_orders", "...`: Every other table starts empty.

### `TestBaselineDownRemovesEveryObject`

TestBaselineDownRemovesEveryObject runs the baseline's down file and asserts the schema holds nothing but the runner-owned schema_migrations ledger, then that the baseline applies cleanly again.

### `queryStrings`

queryStrings runs a single-column text query and returns every row.

## dispute_guard_test.go

B4a's schema guards, tested where no code path can bypass them.

Same argument the schema header makes: an invariant the Go code happens to respect and the schema does not enforce is one a repair script at 3am will break. Every rule below has a Go implementation too; these tests prove the SQL half is real.

### `seedDisputableDeposit`

seedDisputableDeposit builds the minimum a dispute can point at: a subject, a wallet, and a credited deposit with a charge bound to it.

### `TestDisputeStateIsMonotoneInSQL`

TestDisputeStateIsMonotoneInSQL pins the dispute state machine as a trigger.

The three legal shapes are a no-op, a rank increase, and a swap inside the NEEDS_RESPONSE / UNDER_REVIEW pair. Everything else is refused — most importantly a redelivered `charge.dispute.created` after a WON verdict, which is the delivery that would otherwise reopen a settled chargeback and let a second debit land against it.

- `if err := move("UNDER_REVIEW"); err != nil {`: The legal swap inside the live-dispute pair, in both directions: Stripe moves a dispute between them as evidence is submitted and re-requested.
- `if err := move("WARNING"); err == nil {`: Backwards to the inquiry phase is refused: an inquiry withdraws no money, so accepting this would say a chargeback had un-happened.
- `if err := move("NEEDS_RESPONSE"); err == nil {`: And WON is absorbing. Both of these are the deliveries that would let a settled chargeback move again.

### `TestDisputeMoneyStampsAreWriteOnce`

TestDisputeMoneyStampsAreWriteOnce pins the two stamps a second settlement must not be able to revise.

A revised debit is a second withdrawal wearing the first one's id, and a revised compensation hands the customer their money back twice.

- `if _, err := db.Exec(fmt.Sprintf(`: The AMOUNT the debit was computed from is history once the debit exists. A provider that revises it afterwards is an unmodelable state, and the refusal is the point: it pages instead of silently re-basing a debit.
- `if _, err := db.Exec(fmt.Sprintf(`: A compensation cannot exceed the debit it compensates (LG-13 restores the EXACT revocation).

### `TestDepositExposureCannotGoNegative`

TestDepositExposureCannotGoNegative pins the cap the reversal planner enforces in Go.

Two writers, one number, is the drift bug this schema is built to avoid — so `reversible_exposure` is GENERATED and its non-negativity is a CHECK. A reversal beyond the exposure is a customer billed twice for one payment, and the constraint is what makes that unrepresentable rather than merely tested for.

- `const lot = "b4a00003-0000-0000-0000-0000000000a1"`: Credit it, which the settlement command does in one statement with the effect. `SUCCEEDED iff credited` and `grant iff spendable` make every half mandatory, which is why the lot is inserted too.
- `if _, err := db.Exec(fmt.Sprintf(`: Past the credited principal: refused.
- `if _, err := db.Exec(fmt.Sprintf(`: Monotone: money taken back is history.
- `if _, err := db.Exec(fmt.Sprintf(`: A compensation beyond the reversal it compensates: refused.
- `mustExec(t, db, fmt.Sprintf(`: And the exposure comes BACK when the dispute is won.

### `TestOneActiveFreezeHoldPerKey`

TestOneActiveFreezeHoldPerKey pins the partial unique index that makes the freeze a SET rather than a counter.

Two active holds under one key would let one release clear a hold somebody else placed; no re-acquisition after a release would make an escalating inquiry unfreezable. The index permits exactly one of the two.

- `` mustExec(t, db, fmt.Sprintf(` ``: Release it, and the same key may be held again — an inquiry that closed and later escalated takes a FRESH hold with its own timeline.
- `` if _, err := db.Exec(fmt.Sprintf(` ``: A released hold is history: it cannot be un-released, and it cannot be rewritten.

### `refuses`

refuses asserts a statement is REJECTED, and names what was being attempted.

It exists so the negative cases below read as a list of things the schema will not do, rather than as a list of `if err == nil` blocks — and so a guard that stopped guarding fails with the sentence a reader needs instead of "expected an error".

### `TestDisputeIdentityAndAttributionAreImmutable`

TestDisputeIdentityAndAttributionAreImmutable is the refusal half of the guard, and it is a review finding: the guard's largest block had no test that it actually rejects anything.

Re-pointing a dispute at another deposit or another wallet is how ONE chargeback's debit lands on somebody ELSE'S payment — and it is the failure that leaves every equation intact, so nothing downstream notices.

The fixture seeds a SECOND deposit in the same wallet, so the update the guard must refuse is one whose composite foreign key is entirely satisfiable: the guard is the only thing standing between it and a cross-payment debit. The wallet-id case reaches the guard for a different reason worth stating — a referential-integrity check is an AFTER-row trigger and this guard is a BEFORE-row one, so the guard raises first and the refusal is genuinely its own rather than the FK's.

- `` mustExec(t, db, fmt.Sprintf(` ``: A second deposit in the SAME wallet — one customer, two purchases — so the composite key holds for the update the guard has to refuse.
- `refuses(t, db, "re-pointing a dispute at another deposit",`: The cross-payment debit, with its foreign key entirely in order.
- `refuses(t, db, "re-pointing a dispute at another wallet",`: And the wallet, which the BEFORE-row guard reaches ahead of the FK.
- `` refuses(t, db, "rewriting the disputed charge", set(fmt.Sprintf(`stripe_charge_id = '%s'`, chargeB))) ``: The CHARGE is how the dispute was attributed in the first place — through a unique column of ours — so rewriting it rewrites the provenance.
- `` refuses(t, db, "flipping a dispute's livemode", set(`livemode = true`)) ``: The band. A test dispute that could become a live one is a fake chargeback that moves real money.
- `` refuses(t, db, "moving a dispute's opened_at", set(`opened_at = now() - interval '30 days'`)) ``: `opened_at` is what the age alert and the evidence deadline are measured from; `created_at` is when WE first saw it.
- `refuses(t, db, "re-pointing a dispute at another billing subject",`: And the subject rekey, which is BS-13 and a different trigger.
- `` mustExec(t, db, set(`state = 'UNDER_REVIEW', provider_status = 'under_review'`)) ``: NON-VACUOUS: the row is still there and still updatable through the fields that are supposed to move. Without this the block above would pass just as well against a table that rejected every UPDATE.

### `TestDisputeMoneyStampsMustAccountForTheWithdrawal`

TestDisputeMoneyStampsMustAccountForTheWithdrawal is the refusal half of the three CHECK constraints that make a dispute row internally honest.

Each of them had only POSITIVE coverage, which is the shape of test a broken constraint passes silently: every assertion was a row the schema should accept, so dropping the constraint entirely would not have failed the suite.

- `insertDispute(t, db, quoted, dispute, deposit, walletID, subject, charge, "NEEDS_RESPONSE")`: The fixture's withdrawal is 105.50 — the GROSS, principal plus our fee.
- `` refuses(t, db, "a debited amount with no debit decision", set(`debited_amount = 50`)) ``: deposit_disputes_debit_decided — a money figure with no decision behind it is a number nobody can trace back to a settlement.
- `refuses(t, db, "a settled debit that does not account for the whole withdrawal",`: deposit_disputes_debit_accounts_for_amount — the constraint that used to be `<=` and was too weak by exactly the amount that matters. A settled debit of 50 against a withdrawal of 105.50 with no recorded loss passed the old form, and the write-once guard then froze it: the missing 55.50 could never be settled and appeared in no total.
- `` refuses(t, db, "a terminal verdict with no closure stamp", set(`state = 'WON'`)) ``: deposit_disputes_closed_iff_terminal, in BOTH directions. A terminal verdict with no closure stamp leaves the sweep and the ops queue disagreeing about whether the dispute is over; a closure stamp on a live dispute claims a verdict the provider has not reached.
- `refuses(t, db, "a closure stamp on a closed inquiry",`: WARNING_CLOSED is deliberately NOT terminal — an inquiry that closed can still escalate — so stamping it closed is refused too, which is the row most likely to be "fixed" by someone reading the state name.
- `` refuses(t, db, "a compensated amount with no compensation stamp", set(`compensated_amount = 10`)) ``: deposit_disputes_compensation_pair — a stamp and an amount that disagree about whether a compensation happened.
- `` mustExec(t, db, set(`debit_settled_at = now(), debited_amount = 100, platform_loss_amount = 5.50`)) ``: NON-VACUOUS: the settlement the planner actually computes is accepted, and it is accepted because the two halves sum to the withdrawal.

## migrate_down_test.go

### `testDBEnv`

TestDBEnv is the DSN a DB-backed billing test needs. Unset skips, so `go test ./...` needs no infrastructure — the same contract auth's migration tests use.

### `openMigrationTestDB`

openMigrationTestDB provisions a throwaway schema, runs the real billing migrations into it, and returns the handle plus the schema name (raw and quoted).

### `applyMigrationFile`

applyMigrationFile runs one migration file with {{SCHEMA}} substituted the way the runner does, in a single statement batch — so it exercises the same statement grouping production sees.

### `TestSearchPathBindsTheConfiguredSchema`

TestSearchPathBindsTheConfiguredSchema is the integration half of dbutil.WithSearchPath, and it is here rather than in `contract/dbutil` because this is the suite with a real Postgres in front of it.

The unit tests prove the option string is SHAPED right. Only a backend can prove it is ACCEPTED — that the double-quoted identifier survives libpq's `options` splitter, the startup packet and the GUC parser, and that an unqualified read therefore resolves into the migrated schema. The previous implementation returned keyword-form DSNs unchanged, so a caller could have been reading `public` all along and nothing in the suite would have noticed.

- `var n int`: The real assertion. `refund_orders` exists in the migrated schema and nowhere else, so an UNQUALIFIED read of it succeeding is proof the connection resolves into that schema rather than into `public`.
- `kw, kerr := dbutil.WithSearchPath(keywordDSN(t, os.Getenv(testDBEnv)), schema)`: And the same DSN in KEYWORD form, which the earlier implementation passed through untouched — the shape that made this test worth writing.

### `keywordDSN`

keywordDSN rewrites a URL DSN into libpq's keyword form so the integration assertion can exercise both grammars against one database.

### `TestMigrationsUpDownUp`

TestMigrationsUpDownUp is the up/down/up drill, against a real database.

Nothing in the boot path executes a down file (the runner is up-only, R6), so this test is the ONLY thing that runs them — which is the point. A down migration is discovered to be broken during an incident unless something exercises it, and by the time an operator needs one, "we never ran it" is not an acceptable answer for a schema that holds customer money.

Re-applying UP afterwards is the half that catches the subtler bug: a down migration that drops a table but leaves its trigger function, or drops functions in an order that leaves a dependency behind, fails on the second up rather than on the down.

- `"external_refund_settlements", "payment_methods", "setup_intent_operations",`: B4a's per-refund anchor and P2's saved cards.
- `` if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s.schema_migrations`, quoted)); err != nil { ``: Up again. The runner records applied versions, so clear the ledger first — otherwise it would consider every file already applied and do nothing, which would make this half of the test vacuous.

### `TestDownMigrationsLeaveNoOrphanedFunctions`

TestDownMigrationsLeaveNoOrphanedFunctions closes the gap TestMigrationsUpDownUp structurally cannot see.

The re-apply half of the drill uses CREATE OR REPLACE FUNCTION, so a down file that drops its tables and leaves their trigger functions behind passes it silently — which is exactly what the schema did with billing_authorization_immutable and billing_hold_release_is_one_way. The down migration had always been symmetric, so the asymmetry looked like a convention rather than an omission. A rollback that leaves live functions behind in a namespace an operator has been told is vacated is a rollback that did not happen: the next up silently adopts them, and any drift between the abandoned body and the new one is invisible.

This asserts the postcondition directly — no functions of ours survive a full down — rather than naming the two, so a function added by a future migration with no matching drop fails here on the day it is added.

### `TestHotPathIndexesExist`

TestHotPathIndexesExist pins the access paths the money operations depend on.

activeHolds filters authorization_allocations on (wallet_id, released_at IS NULL) and runs on EVERY Authorize and every ExpireGrant. With only the grant_id-keyed partial index, that predicate had no usable path and degraded to a scan of a table that only grows — a discharged hold is KEPT, because it is the record of what was held. An index is not a detail a reviewer can see in a diff of Go code, so it is asserted here.

### `TestLedgerIdentityIsADatabaseConstraint`

TestLedgerIdentityIsADatabaseConstraint pins LG-1 as something the DATABASE enforces, not merely something the service remembers to assert.

The Go-side assertion (billing.Wallet.CheckInvariants) and this CHECK are two independent implementations of one equation on purpose: a bug in either alone cannot commit a broken wallet. This test proves the SQL half is real by attempting the write the equation forbids.

- `if _, err := db.Exec(fmt.Sprintf(`: The same row with a consistent identity must be accepted, so the test is not passing because of an unrelated failure.

### `TestLedgerEffectsAreAppendOnly`

TestLedgerEffectsAreAppendOnly pins LG-I5 as a trigger rather than a convention. An UPDATE that "fixes" an effect destroys the only record of what was actually charged, so the database refuses it.

### `TestEffectSignMatchesType`

TestEffectSignMatchesType pins LG-7a, including the pair whose signs are the REVERSE of the intuitive reading: merge_debt_out is POSITIVE and merge_debt_in is NEGATIVE, because debt LEAVING a subject raises its balance (it owed money and no longer does) while debt ARRIVING lowers the recipient's. A merge modelled as one symmetric pair mis-signs every merge of a subject that owes money — which is the merge most likely to happen.

- `{"expiry_debit", "0", false},`: LG-7a: a zero-amount effect is not lawful.

### `TestSubjectRekeyIsRefused`

TestSubjectRekeyIsRefused pins BS-13 as a trigger on every table that carries a billing subject. There is no code path that may re-point a financial row at a different payer — not a migration, not a repair command, not an admin endpoint — so the guard lives where no code path can bypass it.

### `seedSubjects`

seedSubjects inserts the lifecycle projections a wallet now REQUIRES.

wallets.org_public_id is an FK to billing_subjects, which is what makes "a wallet always has a lifecycle state" a database fact rather than a property of whichever code path happened to insert both. Admission reads that state, so a wallet without one would have to be admitted on a guess.

## migrate_test.go

### `TestMoneyTablesExist`

TestMoneyTablesExist replaces B1's TestNoMoneyTablesBeforeADRs.

That test pinned "the skeleton migration set establishes the schema and the worker-lease table only", and its own doc said to delete it in the PR that legitimately adds the money tables. This is that PR (with ADR-1/2/3 in hand), so the assertion is INVERTED rather than removed: the tables the old test forbade are now required, and a migration set that lost one of them is as much of a regression as one that added them early was.

- `"refund_orders",`: B4b's refund saga. It was on the forbidden list below until this PR, for the reason B1 kept the money tables off it: creating a table before the PR that designs it freezes rows nobody has thought about. This is that PR.
- `"external_refund_settlements",`: Later additions folded into the baseline.
- `for _, table := range []string{"disputes", "refunds"} {`: `disputes` (as opposed to `deposit_disputes`) and `refunds` are names nothing here owns. Keeping them on a forbidden list is what stops a later migration introducing a SECOND table for a state that already has one — two tables that "should" agree about a chargeback or a refund is the shape this list exists to prevent.

### `TestEveryUpMigrationHasADown`

TestEveryUpMigrationHasADown pins that the rollback is written down.

The runner is up-only (production migrations are monotone, AGENTS.md R6), so nothing in the boot path executes a down file — which is exactly why a missing or broken one is discovered during an incident. migrate_down_test.go runs them against a real database; this test makes sure none is simply absent.

### `allMigrationSQL`

allMigrationSQL concatenates every migration of the given suffix, lower-cased and comment-stripped, so a content assertion cannot be satisfied by prose in a header.

### `TestMigrationsAreSchemaTemplated`

TestMigrationsAreSchemaTemplated pins that every explicit schema reference goes through {{SCHEMA}} so TOKEVO_BILLING_DB_SCHEMA actually controls where billing writes. A hardcoded "tokevo_billing" would silently ignore the operator's configuration.

### `stripSQLComments`

stripSQLComments drops whole-line `--` comments so the templating check inspects executable SQL only (the migration header legitimately names the default schema in prose).

### `TestCheckReadyRejectsEmptyDSN`

TestCheckReadyRejectsEmptyDSN pins the fail-closed readiness contract: an unconfigured DSN is NOT ready. The earlier Ping helper returned nil for an empty DSN, so a misconfigured billing replica would have reported ready and then failed every real query.

### `TestCheckReadyRejectsUnreachableDSN`

TestCheckReadyRejectsUnreachableDSN pins that readiness actually reaches the database. Port 1 on loopback has no listener.

## provider_columns_test.go

The multi-provider billing columns, tested where no code path can bypass them: the compatibility arms an OLD replica's writes rely on during the expand release, and the fail-closed shape of the composite uniques beside the global ones.

### `TestProviderDefaultsToStripeForAnOldReplica`

TestProviderDefaultsToStripeForAnOldReplica pins the expand-release contract of the schema: a row inserted WITHOUT the column (an old replica's write) reads as Stripe's, and the CHECK admits exactly the two known names.

- `seedRefundableDeposit(t, db, quoted, subject, walletID, deposit, lot)`: seedRefundableDeposit writes the deposit the way an old replica does: no provider column named.
- `` if _, err := db.Exec(fmt.Sprintf(`UPDATE %s.deposits SET provider = 'airwallex' WHERE deposit_id = '%s'`, ``: The provider is immutable once written (the schema's guard clause).
- `` if _, err := db.Exec(fmt.Sprintf(` ``: And a name this schema does not know is refused at insert (the validated CHECK).

### `TestCompositeUniquesFailClosedBesideTheGlobalOnes`

TestCompositeUniquesFailClosedBesideTheGlobalOnes pins the schema §5: an Airwallex id that happens to equal a Stripe id is refused at insert as a duplicate by the GLOBAL unique that stays until the contract release — never attributed to the other provider's row — while two different ids at two providers coexist.

- `var n int`: The composite index exists and is what the (provider, id) lookup uses.

### `TestRefundStateIsDerivedForAnOldReplicasStripeWrite`

TestRefundStateIsDerivedForAnOldReplicasStripeWrite pins the schema §7/§8: an old replica writes only the raw word, the trigger derives the mapped state, and the moved CHECK refuses SUCCEEDED unless the mapped state is `succeeded` — and a non-Stripe row is never touched by the derivation.

- `` mustExec(t, db, fmt.Sprintf(` ``: The old replica's BindProviderRefund shape: raw word only.
- `` if _, err := db.Exec(fmt.Sprintf(` ``: `cancelled` is normalised; the CHECK then refuses SUCCEEDED over it.
- `const (`: A NON-Stripe row is the adapter's to map: the trigger leaves whatever the new replica wrote, even when the raw word changes without the mapped one.
- `` mustExec(t, db, fmt.Sprintf(`UPDATE %s.refund_orders SET provider_refund_status = 'ACCEPTED' ``: RECEIVED -> ACCEPTED changes the raw word and not the mapped one.

### `TestWalletCustomerSyncMirrorsAnOldReplicasBind`

TestWalletCustomerSyncMirrorsAnOldReplicasBind pins the schema §9's four cases for the sync trigger on `wallets.stripe_customer_id`, and the backfill.

- `` mustExec(t, db, fmt.Sprintf(`UPDATE %s.wallets SET stripe_customer_id = 'cus_a' WHERE wallet_id = '%s'`, qu... ``: Case 1 — ABSENT: an old replica's first bind inserts the row as bound.
- `` mustExec(t, db, fmt.Sprintf(` ``: Case 2 — PRESENT AND UNBOUND: a new replica persisted the operation and crashed; the old replica's result completes it.
- `` mustExec(t, db, fmt.Sprintf(` ``: Case 3 — PRESENT AND BOUND TO THE SAME ID: the new replica's dual write; a no-op on the trigger's side.
- `const (`: Case 4 — PRESENT AND BOUND TO A DIFFERENT ID: the old replica's write is refused. A fresh wallet whose new-table row names one customer while the mirror column is still empty.
- `` if _, err := db.Exec(fmt.Sprintf(`UPDATE %s.wallet_provider_customers SET provider_customer_id = 'cus_x' ``: The write-once guard on the new table: a bound row never rebinds, never leaves `bound`, and the attempt count never decreases.
- `` if _, err := db.Exec(fmt.Sprintf(` ``: One customer id belongs to one wallet, per provider.

### `TestSetupAndPurchaseOperationRequestColumnsAreWriteOnce`

TestSetupAndPurchaseOperationRequestColumnsAreWriteOnce pins the schema §11's new guard clauses for the persisted request material.

## refund_guard_test.go

B4b's schema guards, tested where no code path can bypass them.

Same argument dispute_guard_test.go makes: an invariant the Go code happens to respect and the schema does not enforce is one a repair script at 3am will break. Every rule below has a Go implementation too; these tests prove the SQL half is real — and two of them are regression tests for rules the schema got backwards.

### `seedRefundableDeposit`

seedRefundableDeposit builds the minimum a refund order can point at: a subject, a wallet, a credited deposit with a charge, and the purchased lot.

- `` mustExec(t, db, fmt.Sprintf(` ``: The LOT first: `deposits.grant_id` has an FK onto it, so the other order fails on the deposit insert rather than on anything under test.

### `insertRefundOrder`

insertRefundOrder writes a PENDING order — the state every refund starts from and, until the schema, the state one of them could not leave.

### `TestPendingRefundOrderMayFail`

TestPendingRefundOrderMayFail is the regression test for the CHECK that made cancelling a reservation impossible.

the schema wrote the requested stamp as a biconditional — `(state = 'PENDING') = (requested_at IS NULL)` — whose second half claims every non-PENDING order carries a `requested_at`. An order cancelled before the provider was ever contacted has none, so `CancelRefundReservation` violated the CHECK, its whole transaction rolled back, and the reservation it exists to release stayed on the customer's credit.

- `insertRefundOrder(t, db, quoted, "b4b00001-0000-0000-0000-0000000000f2", deposit, walletID, subject, lot)`: And the shape that is still forbidden: a PENDING order that claims it asked.

### `TestRefundOrderCannotSkipTheProviderRequest`

TestRefundOrderCannotSkipTheProviderRequest pins the edge a RANK comparison let through.

the schema called a transition legal when the new state's rank was strictly greater. PENDING (0) → SUCCEEDED (2) satisfies that, so the guard permitted a row to claim a settled refund for a request the provider never received — and with it a `refund_debit` for money that never left. The application cannot produce that write, which is exactly the argument for putting the rule where a hand-written UPDATE during an incident also meets it.

- `` _, err := db.Exec(fmt.Sprintf(` ``: Everything the OTHER constraints want is supplied, so the only rule left to refuse this is the transition guard.

### `TestSucceededRefundOrderNamesASucceededProviderStatus`

TestSucceededRefundOrderNamesASucceededProviderStatus pins the CHECK that ties our terminal to the provider's word.

A refund can be created `pending` — an ACH return, a bank that takes days — and only a `succeeded` one has moved money. A SUCCEEDED order over a `pending` refund writes a `refund_debit` for money still in flight, and if that refund then fails the customer keeps the credit AND the money.

- `if err := settle("succeeded"); err != nil {`: The same row settles once the provider's own word agrees, so the test is not passing because of an unrelated constraint.

### `TestRefundOrderTransitionsAgreeWithSQL`

TestRefundOrderTransitionsAgreeWithSQL is the two-implementations conformance test the guard's Go mirror exists for.

It walks all SIXTEEN ordered pairs rather than the four legal ones, because the interesting disagreement is an edge one side permits and the other does not — and that is invisible to a test that only checks the edges both sides expect.

- `if from == to {`: The SQL function answers about a real MOVE; the Go mirror also accepts the no-op, because every idempotent replay takes it and the trigger only consults the function when the state actually changes.
- `if billing.CanTransitionRefundOrder("NOT_A_STATE", billing.RefundOrderFailed) {`: An unknown state is legal from nowhere and to nowhere, in both copies.

package database

import (
	"database/sql"
	"fmt"
	"testing"
)

func seedDisputableDeposit(t *testing.T, db *sql.DB, quoted, subject, walletID, depositID, chargeID string) {
	t.Helper()
	seedSubjects(t, db, quoted, subject)
	mustExec(t, db, fmt.Sprintf(
		`INSERT INTO %s.wallets (wallet_id, org_public_id) VALUES ('%s','%s')`,
		quoted, walletID, subject))
	mustExec(t, db, fmt.Sprintf(`
INSERT INTO %s.deposits
  (deposit_id, wallet_id, org_public_id, payment_status, fee_schedule_id, quote_currency,
   principal_minor, fee_minor, tax_minor, gross_minor, principal_amount, livemode,
   stripe_charge_id)
VALUES ('%s','%s','%s','CREATED','launch-usd-v1','USD',10000,550,0,10550,100,false,'%s')`,
		quoted, depositID, walletID, subject, chargeID))
}

func insertDispute(t *testing.T, db *sql.DB, quoted, disputeID, depositID, walletID, subject, chargeID, state string) {
	t.Helper()
	mustExec(t, db, fmt.Sprintf(`
INSERT INTO %s.deposit_disputes
  (dispute_id, deposit_id, wallet_id, org_public_id, stripe_charge_id, livemode,
   provider_status, amount_minor, currency, amount, state, opened_at)
VALUES ('%s','%s','%s','%s','%s',false,'needs_response',10550,'USD',105.50,'%s', now())`,
		quoted, disputeID, depositID, walletID, subject, chargeID, state))
}

func TestDisputeStateIsMonotoneInSQL(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	const (
		subject  = "org_00000000b4a00001"
		walletID = "b4a00001-0000-0000-0000-000000000001"
		deposit  = "b4a00001-0000-0000-0000-0000000000d1"
		charge   = "ch_b4a_guard_1"
		dispute  = "du_b4a_guard_1"
	)
	seedDisputableDeposit(t, db, quoted, subject, walletID, deposit, charge)
	insertDispute(t, db, quoted, dispute, deposit, walletID, subject, charge, "NEEDS_RESPONSE")

	move := func(to string) error {
		var closed string
		switch to {
		case "WON", "LOST", "PREVENTED":
			closed = ", closed_at = now()"
		default:
			closed = ", closed_at = NULL"
		}
		_, err := db.Exec(fmt.Sprintf(
			`UPDATE %s.deposit_disputes SET state = '%s'%s WHERE dispute_id = '%s'`,
			quoted, to, closed, dispute))
		return err
	}

	if err := move("UNDER_REVIEW"); err != nil {
		t.Fatalf("NEEDS_RESPONSE -> UNDER_REVIEW must be legal: %v", err)
	}
	if err := move("NEEDS_RESPONSE"); err != nil {
		t.Fatalf("UNDER_REVIEW -> NEEDS_RESPONSE must be legal: %v", err)
	}
	if err := move("WARNING"); err == nil {
		t.Error("NEEDS_RESPONSE -> WARNING must be refused")
	}
	if err := move("WON"); err != nil {
		t.Fatalf("NEEDS_RESPONSE -> WON must be legal: %v", err)
	}
	if err := move("NEEDS_RESPONSE"); err == nil {
		t.Error("WON -> NEEDS_RESPONSE must be refused: a redelivery must not reopen a settled dispute")
	}
	if err := move("LOST"); err == nil {
		t.Error("WON -> LOST must be refused: money cannot leave again under a dispute that reported it reinstated")
	}
}

func TestDisputeMoneyStampsAreWriteOnce(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	const (
		subject  = "org_00000000b4a00002"
		walletID = "b4a00002-0000-0000-0000-000000000001"
		deposit  = "b4a00002-0000-0000-0000-0000000000d1"
		charge   = "ch_b4a_guard_2"
		dispute  = "du_b4a_guard_2"
	)
	seedDisputableDeposit(t, db, quoted, subject, walletID, deposit, charge)
	insertDispute(t, db, quoted, dispute, deposit, walletID, subject, charge, "NEEDS_RESPONSE")

	mustExec(t, db, fmt.Sprintf(
		`UPDATE %s.deposit_disputes SET debit_settled_at = now(), debited_amount = 100,
		   platform_loss_amount = 5.50 WHERE dispute_id = '%s'`, quoted, dispute))
	if _, err := db.Exec(fmt.Sprintf(
		`UPDATE %s.deposit_disputes SET debited_amount = 90 WHERE dispute_id = '%s'`,
		quoted, dispute)); err == nil {
		t.Error("a settled debit must not be revisable")
	}
	if _, err := db.Exec(fmt.Sprintf(
		`UPDATE %s.deposit_disputes SET amount = 200, amount_minor = 20000 WHERE dispute_id = '%s'`,
		quoted, dispute)); err == nil {
		t.Error("the disputed amount must be immutable once a debit has been applied")
	}
	if _, err := db.Exec(fmt.Sprintf(
		`UPDATE %s.deposit_disputes SET compensated_at = now(), compensated_amount = 150
		 WHERE dispute_id = '%s'`, quoted, dispute)); err == nil {
		t.Error("a compensation larger than its debit must be refused")
	}
	mustExec(t, db, fmt.Sprintf(
		`UPDATE %s.deposit_disputes SET compensated_at = now(), compensated_amount = 100,
		   state = 'WON', closed_at = now() WHERE dispute_id = '%s'`, quoted, dispute))
	if _, err := db.Exec(fmt.Sprintf(
		`UPDATE %s.deposit_disputes SET compensated_amount = 50 WHERE dispute_id = '%s'`,
		quoted, dispute)); err == nil {
		t.Error("a compensation must not be revisable")
	}
}

func TestDepositExposureCannotGoNegative(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	const (
		subject  = "org_00000000b4a00003"
		walletID = "b4a00003-0000-0000-0000-000000000001"
		deposit  = "b4a00003-0000-0000-0000-0000000000d1"
		charge   = "ch_b4a_guard_3"
	)
	seedDisputableDeposit(t, db, quoted, subject, walletID, deposit, charge)
	const lot = "b4a00003-0000-0000-0000-0000000000a1"
	mustExec(t, db, fmt.Sprintf(`
INSERT INTO %s.credit_grants
  (grant_id, wallet_id, org_public_id, kind, source_key, original, remaining, spend_priority)
VALUES ('%s','%s','%s','purchased','%s',100,100,100)`,
		quoted, lot, walletID, subject, deposit))
	mustExec(t, db, fmt.Sprintf(`
UPDATE %s.deposits SET payment_status = 'SUCCEEDED', credited_principal = 100,
  credited_at = now(), grant_id = '%s' WHERE deposit_id = '%s'`, quoted, lot, deposit))

	mustExec(t, db, fmt.Sprintf(
		`UPDATE %s.deposits SET reversed_total = 60 WHERE deposit_id = '%s'`, quoted, deposit))
	var exposure string
	if err := db.QueryRow(fmt.Sprintf(
		`SELECT reversible_exposure::text FROM %s.deposits WHERE deposit_id = '%s'`,
		quoted, deposit)).Scan(&exposure); err != nil {
		t.Fatal(err)
	}
	if exposure != "40.000000000000" {
		t.Errorf("reversible_exposure = %s, want 40 (credited 100 − reversed 60)", exposure)
	}
	if _, err := db.Exec(fmt.Sprintf(
		`UPDATE %s.deposits SET reversed_total = 160 WHERE deposit_id = '%s'`,
		quoted, deposit)); err == nil {
		t.Error("a reversal beyond the credited principal must be refused")
	}
	if _, err := db.Exec(fmt.Sprintf(
		`UPDATE %s.deposits SET reversed_total = 10 WHERE deposit_id = '%s'`,
		quoted, deposit)); err == nil {
		t.Error("reversed_total must not decrease")
	}
	if _, err := db.Exec(fmt.Sprintf(
		`UPDATE %s.deposits SET reversal_compensated_total = 70 WHERE deposit_id = '%s'`,
		quoted, deposit)); err == nil {
		t.Error("reversal_compensated_total must not exceed reversed_total")
	}
	mustExec(t, db, fmt.Sprintf(
		`UPDATE %s.deposits SET reversal_compensated_total = 60 WHERE deposit_id = '%s'`,
		quoted, deposit))
	if err := db.QueryRow(fmt.Sprintf(
		`SELECT reversible_exposure::text FROM %s.deposits WHERE deposit_id = '%s'`,
		quoted, deposit)).Scan(&exposure); err != nil {
		t.Fatal(err)
	}
	if exposure != "100.000000000000" {
		t.Errorf("reversible_exposure after compensation = %s, want 100", exposure)
	}
}

func TestOneActiveFreezeHoldPerKey(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	const (
		subject  = "org_00000000b4a00004"
		walletID = "b4a00004-0000-0000-0000-000000000001"
	)
	seedSubjects(t, db, quoted, subject)
	mustExec(t, db, fmt.Sprintf(
		`INSERT INTO %s.wallets (wallet_id, org_public_id) VALUES ('%s','%s')`,
		quoted, walletID, subject))

	insert := func() error {
		_, err := db.Exec(fmt.Sprintf(`
INSERT INTO %s.wallet_freeze_holds (wallet_id, org_public_id, hold_kind, hold_key, reason)
VALUES ('%s','%s','dispute','du_hold_1','dispute du_hold_1')`, quoted, walletID, subject))
		return err
	}
	if err := insert(); err != nil {
		t.Fatalf("the first hold must be accepted: %v", err)
	}
	if err := insert(); err == nil {
		t.Error("a second ACTIVE hold under one key must be refused")
	}
	mustExec(t, db, fmt.Sprintf(`
UPDATE %s.wallet_freeze_holds SET released_at = now(), release_reason = 'closed'
WHERE hold_key = 'du_hold_1' AND released_at IS NULL`, quoted))
	if err := insert(); err != nil {
		t.Errorf("re-acquiring a released hold must be accepted: %v", err)
	}
	if _, err := db.Exec(fmt.Sprintf(`
UPDATE %s.wallet_freeze_holds SET released_at = NULL, release_reason = NULL
WHERE hold_key = 'du_hold_1' AND released_at IS NOT NULL`, quoted)); err == nil {
		t.Error("un-releasing a freeze hold must be refused")
	}
	if _, err := db.Exec(fmt.Sprintf(`
DELETE FROM %s.wallet_freeze_holds WHERE hold_key = 'du_hold_1'`, quoted)); err == nil {
		t.Error("deleting a freeze hold must be refused: the history is the audit trail")
	}
}

func refuses(t *testing.T, db *sql.DB, what, query string) {
	t.Helper()
	if _, err := db.Exec(query); err == nil {
		t.Errorf("the schema accepted %s; it must be refused", what)
	}
}

func TestDisputeIdentityAndAttributionAreImmutable(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	const (
		subject     = "org_00000000b4a00005"
		walletA     = "b4a00005-0000-0000-0000-000000000001"
		depositA    = "b4a00005-0000-0000-0000-0000000000d1"
		chargeA     = "ch_b4a_guard_5a"
		depositB    = "b4a00005-0000-0000-0000-0000000000d2"
		chargeB     = "ch_b4a_guard_5b"
		otherWallet = "b4a00005-0000-0000-0000-0000000000f1"
		dispute     = "du_b4a_guard_5"
	)
	seedDisputableDeposit(t, db, quoted, subject, walletA, depositA, chargeA)
	mustExec(t, db, fmt.Sprintf(`
INSERT INTO %s.deposits
  (deposit_id, wallet_id, org_public_id, payment_status, fee_schedule_id, quote_currency,
   principal_minor, fee_minor, tax_minor, gross_minor, principal_amount, livemode,
   stripe_charge_id)
VALUES ('%s','%s','%s','CREATED','launch-usd-v1','USD',10000,550,0,10550,100,false,'%s')`,
		quoted, depositB, walletA, subject, chargeB))
	insertDispute(t, db, quoted, dispute, depositA, walletA, subject, chargeA, "NEEDS_RESPONSE")

	set := func(assignments string) string {
		return fmt.Sprintf(`UPDATE %s.deposit_disputes SET %s WHERE dispute_id = '%s'`,
			quoted, assignments, dispute)
	}
	refuses(t, db, "re-pointing a dispute at another deposit",
		set(fmt.Sprintf(`deposit_id = '%s'`, depositB)))
	refuses(t, db, "re-pointing a dispute at another wallet",
		set(fmt.Sprintf(`wallet_id = '%s'`, otherWallet)))
	refuses(t, db, "rewriting the disputed charge", set(fmt.Sprintf(`stripe_charge_id = '%s'`, chargeB)))
	refuses(t, db, "renaming a dispute", set(`dispute_id = 'du_b4a_guard_5_renamed'`))
	refuses(t, db, "flipping a dispute's livemode", set(`livemode = true`))
	refuses(t, db, "changing a dispute's currency", set(`currency = 'EUR'`))
	refuses(t, db, "moving a dispute's opened_at", set(`opened_at = now() - interval '30 days'`))
	refuses(t, db, "moving a dispute's created_at", set(`created_at = now() - interval '30 days'`))
	refuses(t, db, "re-pointing a dispute at another billing subject",
		set(`org_public_id = 'org_00000000b4a00006'`))

	mustExec(t, db, set(`state = 'UNDER_REVIEW', provider_status = 'under_review'`))
	var state, deposit string
	if err := db.QueryRow(fmt.Sprintf(
		`SELECT state, deposit_id::text FROM %s.deposit_disputes WHERE dispute_id = '%s'`,
		quoted, dispute)).Scan(&state, &deposit); err != nil {
		t.Fatal(err)
	}
	if state != "UNDER_REVIEW" {
		t.Errorf("state = %q, want UNDER_REVIEW: the legal update did not land", state)
	}
	if deposit != depositA {
		t.Errorf("deposit_id = %q, want the original %q", deposit, depositA)
	}
}

func TestDisputeMoneyStampsMustAccountForTheWithdrawal(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	const (
		subject  = "org_00000000b4a00007"
		walletID = "b4a00007-0000-0000-0000-000000000001"
		deposit  = "b4a00007-0000-0000-0000-0000000000d1"
		charge   = "ch_b4a_guard_7"
		dispute  = "du_b4a_guard_7"
	)
	seedDisputableDeposit(t, db, quoted, subject, walletID, deposit, charge)
	insertDispute(t, db, quoted, dispute, deposit, walletID, subject, charge, "NEEDS_RESPONSE")
	set := func(assignments string) string {
		return fmt.Sprintf(`UPDATE %s.deposit_disputes SET %s WHERE dispute_id = '%s'`,
			quoted, assignments, dispute)
	}

	refuses(t, db, "a debited amount with no debit decision", set(`debited_amount = 50`))
	refuses(t, db, "a platform loss with no debit decision", set(`platform_loss_amount = 5.50`))

	refuses(t, db, "a settled debit that does not account for the whole withdrawal",
		set(`debit_settled_at = now(), debited_amount = 50, platform_loss_amount = 0`))
	refuses(t, db, "a settled debit that accounts for MORE than the withdrawal",
		set(`debit_settled_at = now(), debited_amount = 100, platform_loss_amount = 50`))

	refuses(t, db, "a terminal verdict with no closure stamp", set(`state = 'WON'`))
	refuses(t, db, "a closure stamp on a live dispute", set(`closed_at = now()`))
	refuses(t, db, "a closure stamp on a closed inquiry",
		fmt.Sprintf(`UPDATE %s.deposit_disputes SET state = 'WARNING_CLOSED', closed_at = now()
		             WHERE dispute_id = '%s'`, quoted, dispute))

	refuses(t, db, "a compensated amount with no compensation stamp", set(`compensated_amount = 10`))
	refuses(t, db, "a compensation stamp for nothing",
		set(`compensated_at = now(), compensated_amount = 0`))

	mustExec(t, db, set(`debit_settled_at = now(), debited_amount = 100, platform_loss_amount = 5.50`))
	var debited, loss, amount string
	if err := db.QueryRow(fmt.Sprintf(
		`SELECT debited_amount::text, platform_loss_amount::text, amount::text
		 FROM %s.deposit_disputes WHERE dispute_id = '%s'`, quoted, dispute)).
		Scan(&debited, &loss, &amount); err != nil {
		t.Fatal(err)
	}
	if debited != "100.000000000000" || loss != "5.500000000000" || amount != "105.500000000000" {
		t.Errorf("settled debit = %s + %s against %s; the legal settlement did not land",
			debited, loss, amount)
	}
}

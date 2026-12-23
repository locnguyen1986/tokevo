package ledger

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
)

func TestOpsReport_AgainstTheRealSchema(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	rep, err := h.store.OpsReport(ctx, fixedNow.Add(-30*24*time.Hour))
	if err != nil {
		t.Fatalf("OpsReport on an empty book: %v", err)
	}
	if rep.WalletTotal != 0 || rep.FrozenWallets != 0 {
		t.Errorf("empty book: %+v", rep)
	}
	if rep.ActiveFeeSchedules < 1 {
		t.Errorf("the seeded launch-usd-v1 schedule should be active, got %d", rep.ActiveFeeSchedules)
	}

	subject := h.subject(t, 1)
	credited := h.deposit(t, subject, "dep_ops_report_1", "10.00", nil)
	if _, err := h.rawPool(t).Exec(ctx, `
INSERT INTO deposits (deposit_id, wallet_id, org_public_id, payment_status, payment_status_at,
                      credited_principal, credited_at, grant_id, fee_schedule_id, quote_currency,
                      principal_minor, fee_minor, tax_minor, gross_minor, principal_amount, quoted_at, livemode)
VALUES (gen_random_uuid(), $1, $2, 'SUCCEEDED', $3, 10, $3, $4, 'launch-usd-v1', 'USD',
        1000, 80, 0, 1080, 10, $3, false)`,
		credited.Wallet.WalletID, subject, fixedNow, credited.GrantID); err != nil {
		t.Fatalf("seed the purchase row: %v", err)
	}

	rep, err = h.store.OpsReport(ctx, fixedNow.Add(-30*24*time.Hour))
	if err != nil {
		t.Fatalf("OpsReport: %v", err)
	}
	if rep.WalletTotal != 1 || len(rep.WalletsByState) != 1 {
		t.Errorf("wallets: total=%d by_state=%+v", rep.WalletTotal, rep.WalletsByState)
	}
	if len(rep.DepositsByStatus) != 1 || rep.DepositsByStatus[0].Count != 1 {
		t.Errorf("deposits by status: %+v", rep.DepositsByStatus)
	}
	if len(rep.DepositsDaily) != 1 || rep.DepositsDaily[0].Count != 1 {
		t.Errorf("daily deposits: %+v", rep.DepositsDaily)
	}

	rows, err := h.store.ListWalletsForOps(ctx, billing.WalletListQuery{Search: subject, Limit: 10})
	if err != nil {
		t.Fatalf("ListWalletsForOps: %v", err)
	}
	if len(rows) != 1 || rows[0].SubjectID != subject || rows[0].LedgerBalance == "" {
		t.Errorf("wallet listing: %+v", rows)
	}
	if wild, err := h.store.ListWalletsForOps(ctx, billing.WalletListQuery{Search: "%"}); err != nil || len(wild) != 0 {
		t.Errorf("wildcard must be literal: %v %d rows", err, len(wild))
	}
	if all, err := h.store.ListWalletsForOps(ctx, billing.WalletListQuery{Limit: 5000}); err != nil || len(all) != 1 {
		t.Errorf("oversized limit must still list: %v %d rows", err, len(all))
	}

	one, err := h.store.ReadWalletForOps(ctx, subject)
	if err != nil || one == nil || one.SubjectID != subject {
		t.Fatalf("ReadWalletForOps: %v %+v", err, one)
	}
	none, err := h.store.ReadWalletForOps(ctx, "org_0000000000000000")
	if err != nil || none != nil {
		t.Errorf("unknown subject must be (nil, nil), got %+v %v", none, err)
	}

	scheds, err := h.store.ListFeeSchedules(ctx)
	if err != nil || len(scheds) == 0 {
		t.Fatalf("ListFeeSchedules: %v %d", err, len(scheds))
	}
	if scheds[0].ID != "launch-usd-v1" || scheds[0].PercentageRate == "" {
		t.Errorf("first schedule: %+v", scheds[0])
	}
}

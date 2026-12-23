package ledger

import (
	"context"
	"testing"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func TestFreezeEpochBumpsOnEveryTransitionAZ34(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x5702)

	epoch := func(want billingcontract.SubjectStatus, step string) int64 {
		t.Helper()
		w := h.wallet(t, subject)
		if got := w.AdmissionStatus(); got != want {
			t.Fatalf("%s: admission status = %q, want %q", step, got, want)
		}
		return w.FreezeEpoch
	}

	h.deposit(t, subject, "dep-az34", "10", nil)
	start := epoch(billingcontract.SubjectStatusOK, "funded")

	if _, err := h.store.ApplyReversal(ctx, billing.ReversalCommand{
		SubjectID:  subject,
		DisputeID:  "ext-refund-az34",
		DepositID:  "dep-az34",
		Amount:     money.MustParse("25"),
		IncurredAt: fixedNow,
		Origin:     billing.ReversalOriginExternalRefund,
		Now:        fixedNow,
	}); err != nil {
		t.Fatalf("apply reversal: %v", err)
	}
	inDebt := epoch(billingcontract.SubjectStatusInDebt, "in debt")
	if inDebt <= start {
		t.Fatalf("freeze_epoch did not advance on the crossing INTO debt (%d -> %d); AZ-34 "+
			"requires it, and without it every outstanding OK lease stays admissible",
			start, inDebt)
	}
	if w := h.wallet(t, subject); w.Frozen() {
		t.Fatal("an external refund must not freeze the wallet; this test would then be " +
			"measuring the freeze bump instead of the debt one")
	}

	h.deposit(t, subject, "dep-az34-repay", "40", nil)
	clear := epoch(billingcontract.SubjectStatusOK, "repaid")
	if clear <= inDebt {
		t.Fatalf("freeze_epoch did not advance on the crossing OUT of debt (%d -> %d)", inDebt, clear)
	}

	if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{
		SubjectID: subject, Freeze: true, Reason: "az-34 test", Actor: "test", Now: fixedNow,
	}); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	frozen := epoch(billingcontract.SubjectStatusFrozen, "frozen")
	if frozen <= clear {
		t.Fatalf("freeze_epoch did not advance on the freeze (%d -> %d)", clear, frozen)
	}
	if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{
		SubjectID: subject, Freeze: false, Reason: "az-34 test", Actor: "test", Now: fixedNow,
	}); err != nil {
		t.Fatalf("unfreeze: %v", err)
	}
	if thawed := epoch(billingcontract.SubjectStatusOK, "thawed"); thawed <= frozen {
		t.Fatalf("freeze_epoch did not advance on the unfreeze (%d -> %d)", frozen, thawed)
	}
}

func TestFreezeEpochDoesNotMoveWithoutACrossing(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0x5703)
	h.deposit(t, subject, "dep-nocross-1", "50", nil)

	before := h.wallet(t, subject).FreezeEpoch
	h.deposit(t, subject, "dep-nocross-2", "25", nil)
	h.authorize(t, subject, "ce-nocross", "10")

	if after := h.wallet(t, subject).FreezeEpoch; after != before {
		t.Fatalf("freeze_epoch moved from %d to %d without a freeze, an unfreeze or a debt "+
			"crossing; a counter that moves on every write invalidates every lease and refuses "+
			"free traffic continuously", before, after)
	}
}

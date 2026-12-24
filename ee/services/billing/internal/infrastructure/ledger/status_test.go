package ledger

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func TestReadSubjectStatusReadsWalletAndLifecycleTogether(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x5701)
	h.deposit(t, subject, "dep-status-1", "40", nil)

	snap, err := h.store.ReadSubjectStatus(ctx, subject)
	if err != nil {
		t.Fatalf("read subject status: %v", err)
	}
	if snap.Wallet.OrgPublicID != subject {
		t.Fatalf("wallet = %q, want %q", snap.Wallet.OrgPublicID, subject)
	}
	if snap.SubjectState != billing.SubjectActive {
		t.Fatalf("lifecycle state = %q, want ACTIVE; a status read must carry the state, not "+
			"assume it", snap.SubjectState)
	}
	if snap.Wallet.LedgerBalance != money.MustParse("40") {
		t.Fatalf("ledger_balance = %s", snap.Wallet.LedgerBalance)
	}
	if snap.Wallet.AdmissionStatus() != billingcontract.SubjectStatusOK {
		t.Fatalf("admission status = %q, want OK", snap.Wallet.AdmissionStatus())
	}
}

func TestReadSubjectStatusRefusesAnUnprovisionedSubject(t *testing.T) {
	h := newHarness(t)
	_, err := h.store.ReadSubjectStatus(context.Background(), "org_00000000deadbeef")
	if err == nil {
		t.Fatal("an unprovisioned subject must not read as a wallet")
	}
	if pe := billing.AsProtocolError(err); pe.Code != billing.CodeWalletNotFound {
		t.Fatalf("code = %q, want %q", pe.Code, billing.CodeWalletNotFound)
	}
}

func TestStatusSnapshotSeesTheFreezeAndItsEpochTogether(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x5706)
	h.deposit(t, subject, "dep-pair", "10", nil)

	before, err := h.store.ReadSubjectStatus(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{
		SubjectID: subject, Freeze: true, Reason: "pairing", Actor: "test", Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	after, err := h.store.ReadSubjectStatus(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	if after.Wallet.AdmissionStatus() != billingcontract.SubjectStatusFrozen {
		t.Fatalf("status = %q, want FROZEN", after.Wallet.AdmissionStatus())
	}
	if after.Wallet.FreezeEpoch <= before.Wallet.FreezeEpoch {
		t.Fatalf("the FROZEN snapshot carries epoch %d and the OK one carried %d; the state and "+
			"the epoch that invalidates it must move together",
			after.Wallet.FreezeEpoch, before.Wallet.FreezeEpoch)
	}
}

func TestProjectedStatusIsAdmissibleByTheCoreSideChecks(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x5707)
	h.deposit(t, subject, "dep-project", "12.5", nil)

	snap, err := h.store.ReadSubjectStatus(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	policy := billing.DefaultStatusPolicy()
	answer, err := billing.ProjectSubjectStatus(subject, snap, policy, fixedNow)
	if err != nil {
		t.Fatalf("project: %v", err)
	}

	if !answer.Activation.ValidUntil.After(fixedNow) {
		t.Fatalf("valid_until %s is not in the future", answer.Activation.ValidUntil)
	}
	if answer.Activation.ValidUntil.Sub(fixedNow) <= time.Minute {
		t.Fatalf("valid_until is only %s ahead; core's default clock-skew allowance is 1m and it "+
			"REFUSES an entry that arrives inside it, so every status read would fail",
			answer.Activation.ValidUntil.Sub(fixedNow))
	}
	if answer.Lease == nil {
		t.Fatal("a funded, unfrozen, ACTIVE subject must get a lease; without one every free " +
			"model request is refused 503 (AT-5)")
	}
	if answer.LeaseNotAfter.After(answer.Activation.ValidUntil) {
		t.Fatalf("the lease (not_after %s) outlives the activation entry (valid_until %s); AZ-35 "+
			"forbids it", answer.LeaseNotAfter, answer.Activation.ValidUntil)
	}
	bound := int64(policy.LeaseTTL / time.Second)
	if problem, ok := answer.Lease.ValidateLeaseBound(bound, bound); !ok {
		t.Fatalf("the lease fails the contract's own bound check: %s", problem)
	}
	if !answer.Lease.LeaseAdmits(fixedNow.Unix(), 0) {
		t.Fatalf("the lease refuses a funded, unfrozen subject (status %q, not_after %d)",
			answer.Lease.Status, answer.Lease.NotAfterUnix)
	}
	if answer.Available != money.MustParse("12.5") {
		t.Fatalf("available = %s", answer.Available)
	}
}

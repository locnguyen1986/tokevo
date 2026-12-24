package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

func TestAmbiguousSuccessIsRecoveredByteIdentically(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBE01)

	h.stripe.setDropNextSessionResponse()
	if _, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: "op-ambiguous", Amount: "25.00", Currency: "USD",
	}); err == nil {
		t.Fatal("the create was supposed to lose its response")
	}
	_, created, _ := h.stripe.counts()
	if created != 1 {
		t.Fatalf("the provider created %d sessions, want 1", created)
	}

	dep := h.sessionlessDeposit(t, subject)

	h.advance(time.Hour)
	if out := h.sweep(t, deposits.ScanFull); out.Failed != 0 {
		t.Fatalf("the re-drive failed (%d); a persisted body must be accepted under the same key",
			out.Failed)
	}
	_, createdAfter, _ := h.stripe.counts()
	if createdAfter != 1 {
		t.Fatalf("the re-drive created a SECOND session (%d total)", createdAfter)
	}
	recovered := h.deposit(t, dep.DepositID)
	if recovered.ProviderSessionID == "" {
		t.Fatal("the re-drive must bind the session the first attempt created")
	}

	h.stripe.pay(recovered.ProviderSessionID)
	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, dep.DepositID, "25.00")
}

func TestASecretRotationDoesNotStrandAnInFlightDeposit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBE02)

	h.stripe.setDropNextSessionResponse()
	if _, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: "op-rotate", Amount: "25.00", Currency: "USD",
	}); err == nil {
		t.Fatal("the create was supposed to lose its response")
	}
	dep := h.sessionlessDeposit(t, subject)

	const newSecret = "b3-test-deposit-binding-secret-0002"
	rotated := h.serviceWith(t, func(c *deposits.Config) {
		c.BindingSecrets = []string{newSecret, testBindingSecret}
	})

	h.advance(time.Hour)
	out, err := rotated.Scan(context.Background(), deposits.ScanOptions{
		Kind: deposits.ScanFull, Limit: 100, AlertAfter: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Failed != 0 {
		t.Fatalf("the re-drive failed across a secret rotation (%d); the persisted body is what "+
			"makes a rotation safe for in-flight deposits", out.Failed)
	}
	_, created, _ := h.stripe.counts()
	if created != 1 {
		t.Fatalf("the rotation produced a second session (%d total)", created)
	}
	recovered := h.deposit(t, dep.DepositID)
	if recovered.ProviderSessionID == "" {
		t.Fatal("the re-drive must bind the original session")
	}

	stored := h.stripe.sessionMetadata(recovered.ProviderSessionID)
	tag := stored[billing.BindingMetadataKey]
	if tag == "" {
		t.Fatal("the session carries no product binding")
	}
	binder, berr := billing.NewDepositBinder([]string{newSecret, testBindingSecret})
	if berr != nil {
		t.Fatal(berr)
	}
	if !binder.Verify(billing.BindingOf(recovered), tag) {
		t.Error("a mid-rotation binder must verify a tag minted under the old secret")
	}
	oldOnly, oerr := billing.NewDepositBinder([]string{testBindingSecret})
	if oerr != nil {
		t.Fatal(oerr)
	}
	if oldOnly.Sign(billing.BindingOf(recovered)) != tag {
		t.Error("the re-drive re-minted the binding tag instead of replaying the persisted one")
	}
}

func TestAParkedDepositLeavesTheSweepAndPagesOnce(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBE03)
	depositID := crashedCreate(t, h, subject, "op-park")

	h.advance(48 * time.Hour)
	if out := h.sweep(t, deposits.ScanFull); out.Failed != 1 {
		t.Fatalf("the first sweep reported %d failures, want 1", out.Failed)
	}
	parked := h.deposit(t, depositID)
	if !parked.Parked() {
		t.Fatal("a deposit with no safe automatic action must be parked")
	}
	if parked.ParkReason == "" {
		t.Error("a park must record why the machine stopped")
	}
	if !parked.Nonterminal() {
		t.Error("parking must not invent a provider verdict")
	}

	for i := 0; i < 3; i++ {
		h.advance(24 * time.Hour)
		if out := h.sweep(t, deposits.ScanFull); out.Visited != 0 {
			t.Fatalf("sweep %d still visits a parked deposit (%d)", i, out.Visited)
		}
	}

	listed, err := h.store.ListNonterminalDeposits(context.Background(),
		billing.DepositSweepQuery{Limit: 50, OldestFirst: true, IncludeParked: true, Now: h.now})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range listed {
		if d.DepositID == depositID {
			found = true
		}
	}
	if !found {
		t.Fatal("the ops listing must show parked deposits; nothing else ever will")
	}

	if _, err := h.store.RecordOperatorReconcile(context.Background(),
		billing.OperatorReconcileCommand{
			DepositID: depositID, Actor: "oncall@tokevo.test",
			Reason: "checking whether a payment exists", Now: h.now,
		}); err != nil {
		t.Fatalf("operator reconcile: %v", err)
	}
	if !h.deposit(t, depositID).Parked() {
		t.Error("the audited request must not un-park; only verified evidence may")
	}
	if _, err := h.svc.ReconcileNow(context.Background(), depositID, billing.ReconcileCandidate{}); err == nil {
		t.Error("a session-less deposit has nothing to re-read; the operator must be told so")
	}
	if !h.deposit(t, depositID).Parked() {
		t.Error("a failed re-read must leave the deposit parked")
	}
}

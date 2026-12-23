package ledger

import (
	"context"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func (h *harness) grantExpiring(t *testing.T, subject, key, amount string, expires *time.Time) billing.Grant {
	t.Helper()
	g, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: key, Kind: billing.GrantPromotional,
		Amount: money.MustParse(amount), ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("create grant %s: %v", key, err)
	}
	return g
}

// storeAt is a second store over the same schema whose clock reads `now`.
func (h *harness) storeAt(t *testing.T, now time.Time) *Store {
	t.Helper()
	s, err := Open(context.Background(), Config{DSN: h.dsn, Schema: h.schema,
		Retention: billing.DefaultRetentionPolicy(), MaxConns: 2, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func assertAvailable(t *testing.T, what string, w billing.Wallet, want string) {
	t.Helper()
	got, err := w.Available()
	if err != nil {
		t.Fatal(err)
	}
	if got != money.MustParse(want) {
		t.Errorf("%s: available = %s, want %s", what, got, want)
	}
}

// Every surface reports what admission would actually spend: a lapsed lot stays
// in the ledger balance, out of `available`, and is never subtracted twice while
// a hold names part of it.
func TestLapsedCreditIsNotAvailable(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 901)
	soon := fixedNow.Add(time.Hour)
	h.grantExpiring(t, subject, "lapsing", "100", &soon)
	h.authorize(t, subject, "ce-held", "10")
	h.deposit(t, subject, "dep-live", "3", nil)
	assertAvailable(t, "before the term elapses", h.wallet(t, subject), "93")

	// At the exact instant of expiry admission already refuses the lot.
	later := h.storeAt(t, soon)
	w, err := later.ReadWallet(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	if w.LedgerBalance != money.MustParse("103") || w.LapsedCredit != money.MustParse("90") {
		t.Fatalf("ledger = %s, lapsed = %s; want 103 and 90: nothing left the ledger and the "+
			"held 10 is already in reserved", w.LedgerBalance, w.LapsedCredit)
	}
	assertAvailable(t, "credits", w, "3")

	snap, err := later.ReadSubjectStatus(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	assertAvailable(t, "subject status", snap.Wallet, "3")
	ops, err := later.ReadWalletForOps(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	if money.MustParse(ops.Available) != money.MustParse("3") {
		t.Errorf("ops wallet available = %s, want 3", ops.Available)
	}
	listed, err := later.ListWalletsForOps(ctx, billing.WalletListQuery{Search: subject})
	if err != nil || len(listed) != 1 || money.MustParse(listed[0].Available) != money.MustParse("3") {
		t.Errorf("ops wallet list = %+v, %v; want one wallet with 3 available", listed, err)
	}

	authorize := func(id, amount string) (billing.OperationResult, error) {
		return later.Authorize(ctx, billing.AuthorizeCommand{ChargeEventID: id, SubjectID: subject,
			MaxAmount: money.MustParse(amount), Currency: "USD", PricingVersion: "pv-1",
			OperationEpoch: soon, Now: soon})
	}
	_, err = authorize("ce-too-much", "3.01")
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Status != 402 || !strings.Contains(pe.Message, "available credit 3.0") {
		t.Fatalf("authorize above the live credit = %v, want 402 naming the 3 that is spendable", err)
	}
	// The wallet an operation returns carries the same figure, whether or not the
	// operation wrote anything.
	issued, err := authorize("ce-fits", "3")
	if err != nil {
		t.Fatal(err)
	}
	assertAvailable(t, "after a hold on the live lot", issued.Wallet, "0")
	replayed, err := authorize("ce-fits", "3")
	if err != nil {
		t.Fatal(err)
	}
	assertAvailable(t, "after a replayed authorize", replayed.Wallet, "0")
}

func TestExpireGrantRefusesALotThatHasNotLapsed(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 902)
	future := fixedNow.Add(time.Microsecond)
	for name, g := range map[string]billing.Grant{
		"a future term": h.grantExpiring(t, subject, "future", "10", &future),
		"no term":       h.grantExpiring(t, subject, "forever", "10", nil),
	} {
		// The command claims a time at which the lot would have lapsed; the store's
		// own clock decides.
		_, err := h.store.ExpireGrant(context.Background(), billing.ExpireGrantCommand{
			SubjectID: subject, GrantID: g.GrantID, Now: fixedNow.Add(time.Hour)})
		if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeGrantNotLapsed {
			t.Errorf("%s: ExpireGrant = %v, want %s", name, err, billing.CodeGrantNotLapsed)
		}
	}
	h.assertBalances(t, subject, "20", "20", "0", "0")
}

func TestListLapsedGrantsLeavesOutWhatAnExpiryWouldDefer(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	past, soon := fixedNow.Add(-time.Hour), fixedNow.Add(time.Hour)

	free := h.subject(t, 903)
	want := h.grantExpiring(t, free, "free", "10", &past)
	h.grantExpiring(t, free, "live", "10", nil)

	held := h.subject(t, 904)
	h.grantExpiring(t, held, "held", "10", &soon)
	h.authorize(t, held, "ce-hold", "1")

	frozen := h.subject(t, 905)
	frozenLot := h.grantExpiring(t, frozen, "frozen", "10", &past)
	if _, err := h.rawPool(t).Exec(ctx,
		`UPDATE wallets SET frozen_at = now(), frozen_reason = 'test' WHERE org_public_id = $1`, frozen); err != nil {
		t.Fatal(err)
	}

	at := fixedNow.Add(2 * time.Hour)
	lots, err := h.store.ListLapsedGrants(ctx, at, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(lots) != 1 || lots[0].GrantID != want.GrantID || lots[0].SubjectID != free {
		t.Fatalf("lapsed lots = %+v, want only the free one", lots)
	}
	// The gauge still counts the deferred ones: they are lapsed and on the books.
	totals, err := h.store.LapsedCreditTotals(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if totals.Lots != 3 || money.MustParse(totals.Amount) != money.MustParse("30") {
		t.Fatalf("lapsed totals = %+v, want 3 lots worth 30", totals)
	}

	// A freeze that lands after the list was read still defers the write.
	_, err = h.store.ExpireGrant(ctx, billing.ExpireGrantCommand{
		SubjectID: frozen, GrantID: frozenLot.GrantID, Now: fixedNow, DeferIfFrozen: true})
	if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeGrantWalletFrozen {
		t.Fatalf("expiring on a frozen wallet = %v, want %s", err, billing.CodeGrantWalletFrozen)
	}
}

func TestListWalletSubjectsPagesThroughEveryWallet(t *testing.T) {
	h := newHarness(t)
	for i := 911; i < 916; i++ {
		h.subject(t, i)
	}
	var seen []string
	for after := ""; ; {
		page, err := h.store.ListWalletSubjects(context.Background(), after, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		seen = append(seen, page...)
		after = page[len(page)-1]
	}
	if len(seen) != 5 {
		t.Fatalf("paged through %d wallets, want 5: %v", len(seen), seen)
	}
}

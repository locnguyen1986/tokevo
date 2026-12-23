package deposits_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func TestCreditedExactlyOnceAcrossRedeliveryScannerAndCrash(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB301)
	res := h.create(t, subject, "op-1", "25.00")
	sess := h.stripe.pay(res.SessionID)

	h.deliver(t, checkoutCompletedEvent("evt_1", sess, false))
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	h.deliver(t, checkoutCompletedEvent("evt_1", sess, false))
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	h.deliver(t, paymentIntentSucceededEvent("evt_2", sess, false, subject, res.DepositID))
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	h.ingest(t, checkoutCompletedEvent("evt_3", sess, false))
	claimed, err := h.svc.Drain(context.Background(), deposits.DrainOptions{
		Owner: "doomed-worker", Lease: time.Second, Limit: 0,
	})
	if err != nil {
		t.Fatalf("claim before the crash: %v", err)
	}
	if claimed == 0 {
		t.Fatal("expected the drain to claim and handle the third event")
	}
	h.advance(time.Minute)
	h.drain(t)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	h.ingest(t, checkoutCompletedEvent("evt_4", sess, false))
	if _, err := h.pool(t).Exec(context.Background(), `
UPDATE payment_events SET state = 'failed', last_error = $2, next_attempt_at = $3
WHERE provider_event_id = $1`, "evt_4", "forced for the replay test", h.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.ReplayInboxEvent(context.Background(), "evt_4",
		"oncall@tokevo", "", "verifying the replay path", h.now); err != nil {
		t.Fatalf("replay: %v", err)
	}
	h.drain(t)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	if got := h.countEffects(t, "debt_repayment", res.DepositID); got != 0 {
		t.Errorf("debt_repayment effects = %d, want 0 (this wallet owed nothing)", got)
	}
}

func TestUnpaidSessionDoesNotCredit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB302)
	res := h.create(t, subject, "op-unpaid", "25.00")
	sess := h.stripe.completeUnpaid(res.SessionID)

	h.deliver(t, checkoutCompletedEvent("evt_unpaid", sess, false))

	if got := h.countEffects(t, "deposit_credit", res.DepositID); got != 0 {
		t.Errorf("an unpaid session produced %d credit effects, want 0", got)
	}
	if got := h.countGrants(t, res.DepositID); got != 0 {
		t.Errorf("an unpaid session minted %d grant lots, want 0", got)
	}
	w := h.wallet(t, subject)
	if !w.LedgerBalance.IsZero() {
		t.Errorf("wallet balance = %s, want 0", w.LedgerBalance)
	}
	d := h.deposit(t, res.DepositID)
	if d.PaymentStatus == billing.PaymentSucceeded {
		t.Error("an unpaid session must not mark the deposit SUCCEEDED")
	}
	if state := h.inboxState(t, "evt_unpaid"); state != "processed" {
		t.Errorf("inbox state = %q, want processed: an unpaid session is handled, not failed", state)
	}
	if !d.Nonterminal() {
		t.Error("an unpaid deposit must remain nonterminal")
	}
	h.assertInvariants(t)
}

func TestLateFailureCannotRegressSucceeded(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB303)
	res := h.create(t, subject, "op-late", "10.00")
	sess := h.stripe.pay(res.SessionID)

	h.deliver(t, checkoutCompletedEvent("evt_paid", sess, false))
	h.assertCreditedOnce(t, subject, res.DepositID, "10.00")

	h.deliver(t, paymentIntentFailedEvent("evt_late_fail", sess, false, res.DepositID))
	h.deliver(t, checkoutExpiredEvent("evt_late_expire", h.stripe.session(res.SessionID), false))

	d := h.deposit(t, res.DepositID)
	if d.PaymentStatus != billing.PaymentSucceeded {
		t.Fatalf("payment_status = %s, want SUCCEEDED: a late failure regressed a settled payment",
			d.PaymentStatus)
	}
	if d.FailureCode != "" {
		t.Errorf("a refused regression must not stamp a failure code, got %q", d.FailureCode)
	}
	for _, id := range []string{"evt_late_fail", "evt_late_expire"} {
		if state := h.inboxState(t, id); state != "processed" {
			t.Errorf("%s inbox state = %q, want processed: refusing the regression IS the handling", id, state)
		}
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "10.00")

	_, err := h.pool(t).Exec(context.Background(),
		`UPDATE deposits SET payment_status = 'FAILED' WHERE deposit_id = $1::uuid`, res.DepositID)
	if err == nil {
		t.Fatal("the deposit trigger must refuse a direct SUCCEEDED -> FAILED write")
	}
	if !strings.Contains(err.Error(), "monotone") {
		t.Errorf("the refusal should name the rule, got: %v", err)
	}
}

func TestPurchaseIdempotency(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB304)

	first := h.create(t, subject, "op-idem", "25.00")
	_, sessionCreatesAfterFirst, _ := h.stripe.counts()
	if sessionCreatesAfterFirst != 1 {
		t.Fatalf("the first create made %d sessions, want 1", sessionCreatesAfterFirst)
	}

	replay := h.create(t, subject, "op-idem", "25.00")
	if !replay.Replayed {
		t.Error("a retry with the same key and amount must report itself as a replay")
	}
	if replay.DepositID != first.DepositID {
		t.Errorf("replay created deposit %s, want the original %s", replay.DepositID, first.DepositID)
	}
	if replay.SessionID != first.SessionID {
		t.Errorf("replay returned session %s, want the original %s", replay.SessionID, first.SessionID)
	}
	if replay.CheckoutURL != first.CheckoutURL {
		t.Error("a replay must return the original checkout URL")
	}
	if replay.CallbackToken != "" {
		t.Error("a replay must not hand out the capability token again")
	}
	if _, sessions, _ := h.stripe.counts(); sessions != 1 {
		t.Errorf("a replay created %d sessions in total, want 1", sessions)
	}

	_, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: "op-idem", Amount: "50.00", Currency: "USD",
	})
	if err == nil {
		t.Fatal("the same key with a different amount must be a conflict")
	}
	pe := billing.AsProtocolError(err)
	if pe.Status != 409 || pe.Code != billing.CodePurchaseKeyConflict {
		t.Errorf("got %d %s, want 409 %s", pe.Status, pe.Code, billing.CodePurchaseKeyConflict)
	}

	second := h.create(t, subject, "op-idem-2", "25.00")
	if second.DepositID == first.DepositID {
		t.Error("a new client key must produce a new deposit")
	}
	if _, sessions, _ := h.stripe.counts(); sessions != 2 {
		t.Errorf("two distinct purchases created %d sessions, want 2", sessions)
	}

	other := h.subject(t, 0xB305)
	third := h.create(t, other, "op-idem", "25.00")
	if third.Replayed {
		t.Error("the same key under a different org is not a replay")
	}
}

func TestPurchaseIdempotencyRecoversACrashedProviderCall(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB306)

	h.stripe.setFailNextSessionCreate()
	_, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: "op-crash", Amount: "25.00", Currency: "USD",
	})
	if err == nil {
		t.Fatal("expected the provider failure to surface")
	}
	pe := billing.AsProtocolError(err)
	if !pe.Retryable {
		t.Errorf("a provider 5xx must be retryable, got %+v", pe)
	}

	deps, lerr := h.store.ListNonterminalDeposits(context.Background(), billing.DepositSweepQuery{Limit: 10})
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(deps) != 1 {
		t.Fatalf("expected exactly one orphaned nonterminal deposit, got %d", len(deps))
	}
	orphan := deps[0]
	if orphan.ProviderSessionID != "" {
		t.Fatal("the orphan should have no session")
	}
	if orphan.PaymentStatus != billing.PaymentCreated {
		t.Errorf("orphan status = %s, want CREATED", orphan.PaymentStatus)
	}

	retry := h.create(t, subject, "op-crash", "25.00")
	if retry.DepositID != orphan.DepositID {
		t.Errorf("the retry created deposit %s instead of recovering %s",
			retry.DepositID, orphan.DepositID)
	}
	if retry.SessionID == "" {
		t.Fatal("the retry must produce a checkout session")
	}

	h2 := newHarness(t)
	subject2 := h2.subject(t, 0xB307)
	h2.stripe.setFailNextSessionCreate()
	_, _ = h2.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject2, ClientOpKey: "op-crash-2", Amount: "25.00", Currency: "USD",
	})
	res := h2.sweep(t, deposits.ScanFull)
	if res.Visited != 1 {
		t.Fatalf("the full sweep visited %d deposits, want 1", res.Visited)
	}
	recovered, lerr := h2.store.ListNonterminalDeposits(context.Background(), billing.DepositSweepQuery{Limit: 10})
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(recovered) != 1 || recovered[0].ProviderSessionID == "" {
		t.Fatal("the sweep must re-drive a checkout for a deposit that never got one")
	}
}

func TestConcurrentFirstDepositsCreateOneStripeCustomer(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB308)

	const concurrency = 8
	var wg sync.WaitGroup
	results := make([]deposits.CreateResponse, concurrency)
	errs := make([]error, concurrency)
	start := make(chan struct{})
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = h.svc.Create(context.Background(), deposits.CreateRequest{
				SubjectID:   subject,
				ClientOpKey: "concurrent-" + string(rune('a'+i)),
				Amount:      "5.00",
				Currency:    "USD",
			})
		}(i)
	}
	close(start)
	wg.Wait()

	succeeded := 0
	for i, err := range errs {
		if err != nil {
			t.Errorf("concurrent create %d failed: %v", i, err)
			continue
		}
		succeeded++
		if results[i].DepositID == "" {
			t.Errorf("concurrent create %d produced no deposit", i)
		}
	}
	if succeeded != concurrency {
		t.Fatalf("%d of %d concurrent purchases succeeded; all should", succeeded, concurrency)
	}

	customers, sessions, _ := h.stripe.counts()
	if customers != 1 {
		t.Errorf("the provider created %d customers, want exactly 1", customers)
	}
	if sessions != concurrency {
		t.Errorf("the provider created %d sessions, want %d (one per distinct client key)",
			sessions, concurrency)
	}
	w := h.wallet(t, subject)
	if w.StripeCustomerID == "" {
		t.Fatal("the wallet was never bound to a customer")
	}

	_, err := h.pool(t).Exec(context.Background(),
		`UPDATE wallets SET stripe_customer_id = 'cus_attacker' WHERE org_public_id = $1`, subject)
	if err == nil {
		t.Fatal("rebinding a wallet's Stripe customer must be refused")
	}
	if !strings.Contains(err.Error(), "already bound") {
		t.Errorf("the refusal should say the wallet is already bound, got: %v", err)
	}
}

func TestDepositRepaysDebtFirst(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB30A)

	h.manufactureDebt(t, subject, "b30a", "20.00")

	res := h.create(t, subject, "op-debt", "25.00")
	sess := h.stripe.pay(res.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_debt", sess, false))

	d := h.deposit(t, res.DepositID)
	if d.DebtRepaidAmount != money.MustParse("20.00") {
		t.Errorf("debt_repaid_amount = %s, want 20.00", d.DebtRepaidAmount)
	}
	if d.CreditedPrincipal != money.MustParse("25.00") {
		t.Errorf("credited_principal = %s, want the whole 25.00 principal", d.CreditedPrincipal)
	}
	if got := h.countEffects(t, "debt_repayment", res.DepositID); got != 1 {
		t.Errorf("debt_repayment effects = %d, want 1", got)
	}
	if got := h.countEffects(t, "deposit_credit", res.DepositID); got != 1 {
		t.Errorf("deposit_credit effects = %d, want 1", got)
	}
	w := h.wallet(t, subject)
	if !w.OutstandingDebt.IsZero() {
		t.Errorf("outstanding_debt = %s, want 0", w.OutstandingDebt)
	}
	if w.GrantRemainingTotal != money.MustParse("5.00") {
		t.Errorf("grant_remaining_total = %s, want 5.00", w.GrantRemainingTotal)
	}
	h.assertInvariants(t)

	h.deliver(t, checkoutCompletedEvent("evt_debt_again", sess, false))
	again := h.deposit(t, res.DepositID)
	if again.DebtRepaidAmount != money.MustParse("20.00") {
		t.Errorf("the LG-23 snapshot was recomputed on redelivery: %s", again.DebtRepaidAmount)
	}
	if got := h.countEffects(t, "deposit_credit", res.DepositID); got != 1 {
		t.Errorf("a redelivery added a credit effect: %d", got)
	}
	h.assertInvariants(t)
}

func TestSweepBacksOffAndAlerts(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB30B)
	res := h.create(t, subject, "op-backoff", "25.00")

	h.stripe.setFailSessionReads(true)
	var prevNext time.Time
	for attempt := 1; attempt <= 4; attempt++ {
		h.advance(time.Hour)
		out := h.sweep(t, deposits.ScanFull)
		if out.Failed != 1 {
			t.Fatalf("attempt %d: sweep failed %d deposits, want 1", attempt, out.Failed)
		}
		d := h.deposit(t, res.DepositID)
		if d.ReconcileAttempts != attempt {
			t.Errorf("attempt %d: reconcile_attempts = %d", attempt, d.ReconcileAttempts)
		}
		if d.LastError == "" {
			t.Error("a failed reconcile must record why")
		}
		if d.PaymentStatus.IsTerminal() {
			t.Fatalf("a provider read failure moved the deposit to %s; only the provider's word "+
				"or an operator's may do that", d.PaymentStatus)
		}
		if attempt > 1 {
			gap := d.NextReconcileAt.Sub(h.now)
			prevGap := prevNext.Sub(h.now.Add(-time.Hour))
			if gap < prevGap {
				t.Errorf("attempt %d: the backoff shrank from %s to %s", attempt, prevGap, gap)
			}
		}
		prevNext = d.NextReconcileAt
	}

	h.stripe.setFailSessionReads(false)
	h.stripe.pay(res.SessionID)
	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	if d := h.deposit(t, res.DepositID); d.LastError != "" {
		t.Errorf("a recovered deposit still displays %q", d.LastError)
	}
}

func TestSweepReachesDepositsOlderThanTheShortWindow(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB30C)
	res := h.create(t, subject, "op-ancient", "25.00")

	h.advance(30 * 24 * time.Hour)
	h.stripe.pay(res.SessionID)

	short, err := h.svc.Scan(context.Background(), deposits.ScanOptions{
		Kind: deposits.ScanShort, RecentWindow: 2 * time.Hour, Limit: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if short.Visited != 0 {
		t.Errorf("the short scan visited %d aged deposits; its window should exclude them", short.Visited)
	}
	if got := h.countEffects(t, "deposit_credit", res.DepositID); got != 0 {
		t.Fatal("the short scan should not have credited an out-of-window deposit")
	}

	full := h.sweep(t, deposits.ScanFull)
	if full.Visited != 1 {
		t.Fatalf("the full sweep visited %d deposits, want 1: a 30-day-old deposit must still be swept",
			full.Visited)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}

func TestShortScanReachesARecentDueDeposit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB30C+1)
	fresh := h.create(t, subject, "op-recent", "5.00")
	h.stripe.pay(fresh.SessionID)

	h.advance(time.Minute)
	out, err := h.svc.Scan(context.Background(), deposits.ScanOptions{
		Kind: deposits.ScanShort, RecentWindow: 2 * time.Hour, Limit: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Visited != 1 {
		t.Fatalf("the short scan visited %d deposits, want the 1 recent due one", out.Visited)
	}
	h.assertCreditedOnce(t, subject, fresh.DepositID, "5.00")
}

func TestManualCloseStopsTheSweepWithoutRewritingTheProvider(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB30D)
	res := h.create(t, subject, "op-close", "25.00")

	closed, err := h.store.CloseDepositManually(context.Background(), billing.CloseDepositCommand{
		DepositID: res.DepositID, Actor: "oncall@tokevo",
		Reason: "Stripe confirmed the session was never created", Now: h.now,
	})
	if err != nil {
		t.Fatalf("manual close: %v", err)
	}
	if closed.PaymentStatus != billing.PaymentCheckoutCreated {
		t.Errorf("a manual close rewrote the provider status to %s", closed.PaymentStatus)
	}
	if closed.Nonterminal() {
		t.Error("a closed deposit must leave the sweep")
	}
	if closed.DisplayStatus() != "closed" {
		t.Errorf("display status = %q, want closed", closed.DisplayStatus())
	}
	if out := h.sweep(t, deposits.ScanFull); out.Visited != 0 {
		t.Errorf("the sweep still visits a closed deposit (%d)", out.Visited)
	}

	var action, actor, reason string
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT action, actor, reason FROM billing_ops_audit WHERE target_id = $1`,
		res.DepositID).Scan(&action, &actor, &reason); err != nil {
		t.Fatalf("the manual close was not audited: %v", err)
	}
	if action != "deposit_manual_close" || actor != "oncall@tokevo" || reason == "" {
		t.Errorf("audit row = (%s, %s, %q)", action, actor, reason)
	}

	if _, err := h.store.CloseDepositManually(context.Background(), billing.CloseDepositCommand{
		DepositID: res.DepositID, Actor: "a", Reason: "b", Now: h.now,
	}); err == nil {
		t.Error("closing an already-closed deposit must be refused")
	}

	other := h.create(t, subject, "op-close-2", "25.00")
	sess := h.stripe.pay(other.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_close2", sess, false))
	if _, err := h.store.CloseDepositManually(context.Background(), billing.CloseDepositCommand{
		DepositID: other.DepositID, Actor: "a", Reason: "b", Now: h.now,
	}); err == nil {
		t.Error("closing a credited deposit must be refused")
	}
}

func TestFeeQuoteSnapshotIsImmutable(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB30E)
	res := h.create(t, subject, "op-quote", "15.00")

	d := h.deposit(t, res.DepositID)
	if d.Quote.FeeMinor != 83 {
		t.Errorf("fee = %d, want 83 (5.5%% of $15.00 is 82.5c, rounded half-up)", d.Quote.FeeMinor)
	}
	if d.Quote.GrossMinor != 1583 {
		t.Errorf("gross = %d, want 1583", d.Quote.GrossMinor)
	}
	if d.Quote.ScheduleID != "launch-usd-v1" {
		t.Errorf("schedule id = %q, want launch-usd-v1", d.Quote.ScheduleID)
	}
	if d.Quote.PrincipalAmount != money.MustParse("15.00") {
		t.Errorf("principal amount = %s, want 15.00", d.Quote.PrincipalAmount)
	}

	if _, err := h.pool(t).Exec(context.Background(), `
INSERT INTO fee_schedules
  (fee_schedule_id, version, currency, effective_from, percentage_rate,
   min_fee_minor, min_principal_minor, max_principal_minor, minor_unit_scale, rounding_mode)
VALUES ('other-eur-v1', 1, 'EUR', 'epoch', 0.05, 100, 500, 1000000, 2, 'ceil')`); err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{
		"fee_minor = 1", "principal_minor = 1", "gross_minor = 1",
		"tax_minor = 1", "fee_schedule_id = 'other-eur-v1'", "livemode = true",
		"quote_currency = 'EUR'", "principal_amount = 1",
		"credit_refundable_until = now()",
	} {
		_, err := h.pool(t).Exec(context.Background(),
			`UPDATE deposits SET `+col+` WHERE deposit_id = $1::uuid`, res.DepositID)
		if err == nil {
			t.Errorf("UPDATE deposits SET %s must be refused (LG-27)", col)
			continue
		}
		if !strings.Contains(err.Error(), "immutable") {
			t.Errorf("the refusal for %q should name immutability, got: %v", col, err)
		}
	}
}

func TestCentAlignmentAndBoundsAreRefusedAtTheBoundary(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB30F)

	cases := map[string]struct {
		amount string
		code   string
	}{
		"sub-cent":           {"25.005", billing.CodeAmountNotCentAligned},
		"twelve decimals":    {"25.000000000001", billing.CodeAmountNotCentAligned},
		"below the $5 floor": {"4.99", billing.CodeAmountOutOfRange},
		"above the $25k cap": {"25000.01", billing.CodeAmountOutOfRange},
		"zero":               {"0.00", billing.CodeInvalidRequest},
		"negative":           {"-25.00", billing.CodeInvalidRequest},
		"not a number":       {"twenty five", billing.CodeInvalidRequest},
		"exponent notation":  {"2.5e1", billing.CodeInvalidRequest},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := h.svc.Create(context.Background(), deposits.CreateRequest{
				SubjectID: subject, ClientOpKey: "bad-" + name, Amount: tc.amount, Currency: "USD",
			})
			if err == nil {
				t.Fatalf("%q must be refused", tc.amount)
			}
			if pe := billing.AsProtocolError(err); pe.Code != tc.code {
				t.Errorf("%q: code = %q, want %q", tc.amount, pe.Code, tc.code)
			}
		})
	}
	for i, amount := range []string{"5.00", "25000.00"} {
		if _, err := h.svc.Create(context.Background(), deposits.CreateRequest{
			SubjectID: subject, ClientOpKey: "edge-" + string(rune('a'+i)),
			Amount: amount, Currency: "USD",
		}); err != nil {
			t.Errorf("%s is inside D4's bounds and must be accepted: %v", amount, err)
		}
	}
	_, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, Amount: "25.00", Currency: "USD",
	})
	if err == nil || !errors.Is(billing.AsProtocolError(err), billing.AsProtocolError(err)) {
		t.Fatal("a purchase without a client key must be refused")
	}
	if pe := billing.AsProtocolError(err); pe.Code != billing.CodeInvalidRequest {
		t.Errorf("missing key: code = %q", pe.Code)
	}
}

func TestUnattributedEventIsRecordedNotFailed(t *testing.T) {
	h := newHarness(t)
	stranger := &fakeSession{
		ID: "cs_not_ours", AmountTotal: 1234, Currency: "USD",
		Status: "complete", PaymentStatus: "paid",
		PaymentIntentID: "pi_not_ours", Metadata: map[string]string{},
	}
	h.deliver(t, checkoutCompletedEvent("evt_stranger", stranger, false))
	if state := h.inboxState(t, "evt_stranger"); state != "processed" {
		t.Errorf("inbox state = %q, want processed", state)
	}
	var command *string
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT settlement_command FROM payment_events WHERE provider_event_id = 'evt_stranger'`).
		Scan(&command); err != nil {
		t.Fatal(err)
	}
	if command != nil {
		t.Errorf("an unattributed event recorded settlement command %q", *command)
	}
}

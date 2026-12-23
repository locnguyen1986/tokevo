package deposits_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func (h *harness) createElements(t *testing.T, subject, key, amount string, mutate func(*deposits.CreateRequest)) deposits.CreateResponse {
	t.Helper()
	req := deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: key, Amount: amount, Currency: "USD",
		Mode: "elements", PrincipalEmail: "dev@example.test",
	}
	if mutate != nil {
		mutate(&req)
	}
	res, err := h.svc.Create(context.Background(), req)
	if err != nil {
		t.Fatalf("create elements deposit (%s): %v", key, err)
	}
	return res
}

func (h *harness) saveCard(t *testing.T, subject, key, brand, last4 string) billing.PaymentMethod {
	t.Helper()
	si, err := h.svc.CreateSetupIntent(context.Background(), subject, key, "dev@example.test")
	if err != nil {
		t.Fatalf("create setup intent: %v", err)
	}
	card := h.stripe.attachCard(si.SetupIntentID, brand, last4)
	h.deliver(t, setupIntentSucceededEvent("evt_"+key, h.stripe.setupByID[si.SetupIntentID]))
	cards, err := h.svc.ListPaymentMethods(context.Background(), subject)
	if err != nil {
		t.Fatalf("list cards: %v", err)
	}
	for _, c := range cards {
		if c.ProviderPaymentMethodID == card.ID {
			return c
		}
	}
	t.Fatalf("card %s was not recorded after setup_intent.succeeded", card.ID)
	return billing.PaymentMethod{}
}

func TestElementsDepositCreditsExactlyOnce(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0x2001)

	res := h.createElements(t, subject, "el-1", "25.00", nil)
	if res.DepositKind != "elements" || res.PaymentIntentID == "" || res.ClientSecret == "" {
		t.Fatalf("elements create answered %+v; want an intent and a client secret", res)
	}
	if res.CheckoutURL != "" || res.SessionID != "" {
		t.Fatalf("an elements deposit must carry no checkout session, got %+v", res)
	}
	if res.Status != string(billing.PaymentCheckoutCreated) {
		t.Fatalf("status = %s, want CHECKOUT_CREATED for an unconfirmed intent", res.Status)
	}
	dep := h.deposit(t, res.DepositID)
	if dep.Kind != billing.DepositKindElements || dep.ProviderPaymentID != res.PaymentIntentID {
		t.Fatalf("deposit row kind=%s intent=%s; want elements/%s", dep.Kind, dep.ProviderPaymentID, res.PaymentIntentID)
	}

	if got := h.stripe.customerEmail(dep.ProviderCustomerID); got != "dev@example.test" {
		t.Fatalf("stripe customer email = %q, want the principal's", got)
	}

	again := h.createElements(t, subject, "el-1", "25.00", nil)
	if !again.Replayed || again.PaymentIntentID != res.PaymentIntentID || again.ClientSecret != res.ClientSecret {
		t.Fatalf("replay answered %+v; want the stored intent and secret", again)
	}

	pi := h.stripe.payIntent(res.PaymentIntentID)
	h.deliver(t, intentSucceededEvent("evt_el_1", pi))
	h.deliver(t, intentSucceededEvent("evt_el_1", pi))
	h.deliver(t, intentSucceededEvent("evt_el_1b", pi))
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, res.DepositID, "25")

	final := h.deposit(t, res.DepositID)
	if final.ProviderReceiptURL == "" || final.CardBrand != "visa" || final.CardLast4 != "4242" {
		t.Fatalf("receipt facts not stamped: url=%q brand=%q last4=%q", final.ProviderReceiptURL, final.CardBrand, final.CardLast4)
	}
	if final.ProviderChargeID != pi.ChargeID || final.ProviderSettlementID != pi.BalanceTxnID {
		t.Fatalf("charge provenance not stamped: %+v", final)
	}
	if cmd := h.settlementCommand(t, "evt_el_1"); cmd != billing.DepositCreditCommand(res.DepositID) {
		t.Fatalf("settlement command on the event = %q", cmd)
	}
}

func TestAbandonedIntentIsCancelledAtTheProvider(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0x2002)
	res := h.createElements(t, subject, "el-abandon", "10.00", nil)

	h.advance(30 * time.Minute)
	h.sweep(t, deposits.ScanFull)
	if got := h.deposit(t, res.DepositID).PaymentStatus; got.IsTerminal() {
		t.Fatalf("inside the TTL the deposit must stay nonterminal, got %s", got)
	}
	h.advance(45 * time.Minute)
	h.sweep(t, deposits.ScanFull)
	dep := h.deposit(t, res.DepositID)
	if dep.PaymentStatus != billing.PaymentCancelled {
		t.Fatalf("past the TTL the deposit should be CANCELLED, got %s", dep.PaymentStatus)
	}
	if h.stripe.intent(res.PaymentIntentID).Status != "canceled" {
		t.Fatal("the intent must be canceled at the provider, not only locally")
	}
	if _, _, cancels, _, _ := h.stripe.selfServeCounts(); cancels != 1 {
		t.Fatalf("cancel calls = %d, want 1", cancels)
	}
}

func TestSavedCardsFollowTheProvider(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x2003)

	first := h.saveCard(t, subject, "si-1", "visa", "4242")
	if !first.IsDefault {
		t.Fatal("the first saved card must become the default")
	}
	replay, err := h.svc.CreateSetupIntent(ctx, subject, "si-1", "dev@example.test")
	if err != nil || !replay.Replayed {
		t.Fatalf("replayed setup intent = %+v, %v; want Replayed", replay, err)
	}
	second := h.saveCard(t, subject, "si-2", "mastercard", "5555")
	if second.IsDefault {
		t.Fatal("a second card must not displace the default")
	}
	cards, _ := h.svc.ListPaymentMethods(ctx, subject)
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2", len(cards))
	}

	res, err := h.svc.DetachPaymentMethod(ctx, subject, first.PaymentMethodID)
	if err != nil {
		t.Fatalf("detach: %v", err)
	}
	if res.PromotedDefault == nil || res.PromotedDefault.PaymentMethodID != second.PaymentMethodID {
		t.Fatalf("detaching the default must promote the next card, got %+v", res.PromotedDefault)
	}
	cards, _ = h.svc.ListPaymentMethods(ctx, subject)
	if len(cards) != 1 || !cards[0].IsDefault || cards[0].PaymentMethodID != second.PaymentMethodID {
		t.Fatalf("after detach: %+v", cards)
	}
	other := h.subject(t, 0x2004)
	if _, err := h.svc.DetachPaymentMethod(ctx, other, second.PaymentMethodID); billing.AsProtocolError(err).Status != 404 {
		t.Fatalf("foreign detach = %v, want 404", err)
	}

	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "5", Amount: "20",
	}); err != nil {
		t.Fatalf("enable auto top-up: %v", err)
	}
	_, _, _, _, listsBefore := h.stripe.selfServeCounts()
	_, err = h.svc.DetachPaymentMethod(ctx, subject, second.PaymentMethodID)
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Status != 409 || pe.Code != billing.CodeConflict {
		t.Fatalf("detaching the last card with auto top-up on = %v; want 409 conflict", err)
	}
	if h.stripe.cardsByID[second.ProviderPaymentMethodID].CustomerID == "" {
		t.Fatal("a refused detach must not have detached the card at the provider")
	}
	_ = listsBefore

	h.deliver(t, paymentMethodDetachedEvent("evt_pm_det", second.ProviderPaymentMethodID))
	policy, err := h.svc.ReadAutoTopup(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	if policy.DefaultCard != nil {
		t.Fatal("after payment_method.detached the policy must have no default card")
	}
}

func TestAutoTopupChargesOnceAcrossReplicas(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x2010)
	h.saveCard(t, subject, "si-at", "visa", "4242")
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "10", Amount: "20",
	}); err != nil {
		t.Fatalf("enable: %v", err)
	}

	replica := h.serviceWith(t, func(*deposits.Config) {})
	var wg sync.WaitGroup
	results := make([]deposits.AutoTopupResult, 2)
	for i, svc := range []*deposits.Service{h.svc, replica} {
		wg.Add(1)
		go func(i int, svc *deposits.Service) {
			defer wg.Done()
			res, err := svc.RunAutoTopup(ctx, 30*time.Second)
			if err != nil {
				t.Errorf("replica %d: %v", i, err)
			}
			results[i] = res
		}(i, svc)
	}
	wg.Wait()
	if results[0].Charged+results[1].Charged != 1 || results[0].Errors+results[1].Errors != 0 {
		t.Fatalf("two replicas charged %d/%d (errors %d/%d); want exactly one charge",
			results[0].Charged, results[1].Charged, results[0].Errors, results[1].Errors)
	}
	deps, err := h.store.ListDepositsBySubject(ctx, billing.DepositHistoryQuery{SubjectID: subject})
	if err != nil || len(deps) != 1 {
		t.Fatalf("deposits = %d (%v), want exactly 1", len(deps), err)
	}
	if deps[0].Kind != billing.DepositKindAutoTopup {
		t.Fatalf("kind = %s, want auto_topup", deps[0].Kind)
	}
	h.assertCreditedOnce(t, subject, deps[0].DepositID, "20")
	policy, _ := h.svc.ReadAutoTopup(ctx, subject)
	if policy.LastDepositID != deps[0].DepositID || policy.Failures != 0 {
		t.Fatalf("policy after success = %+v", policy)
	}
	res, _ := h.svc.RunAutoTopup(ctx, 30*time.Second)
	if res.Candidates != 0 {
		t.Fatalf("a topped-up wallet is not a candidate, got %d", res.Candidates)
	}

	declined := h.subject(t, 0x2011)
	card := h.saveCard(t, declined, "si-dec", "visa", "0002")
	h.stripe.setDecline(card.ProviderPaymentMethodID, "insufficient_funds")
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: declined, Enabled: true, Threshold: "10", Amount: "20",
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		h.advance(time.Minute)
		res, err := h.svc.RunAutoTopup(ctx, 30*time.Second)
		if err != nil || res.Declined != 1 {
			t.Fatalf("pass %d: %+v %v; want one decline", i, res, err)
		}
	}
	policy, _ = h.svc.ReadAutoTopup(ctx, declined)
	if policy.Enabled || policy.Failures != 2 || policy.DisabledReason != "insufficient_funds" {
		t.Fatalf("after two declines the policy should be off with the decline code, got %+v", policy)
	}
	failed, _ := h.store.ListDepositsBySubject(ctx, billing.DepositHistoryQuery{SubjectID: declined})
	if len(failed) != 2 || failed[0].PaymentStatus != billing.PaymentFailed || failed[0].FailureCode != "insufficient_funds" {
		t.Fatalf("declined deposits = %+v", failed)
	}
	if w := h.wallet(t, declined); !w.LedgerBalance.IsZero() {
		t.Fatalf("a declined charge must credit nothing, balance = %s", w.LedgerBalance)
	}

	frozen := h.subject(t, 0x2012)
	h.saveCard(t, frozen, "si-fr", "visa", "4242")
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: frozen, Enabled: true, Threshold: "10", Amount: "20",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{
		SubjectID: frozen, Freeze: true, Reason: "test", Actor: "test", Now: h.now,
	}); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	indebted := h.subject(t, 0x2013)
	h.saveCard(t, indebted, "si-debt", "visa", "4242")
	h.manufactureDebt(t, indebted, "at-debt", "20.00")
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: indebted, Enabled: true, Threshold: "10", Amount: "20",
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Minute)
	res, err = h.svc.RunAutoTopup(ctx, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.Candidates != 0 {
		t.Fatalf("frozen and indebted wallets must not be candidates, got %d", res.Candidates)
	}
	h.assertInvariants(t)
}

func TestAutoTopupRefusesEnablingWithoutACard(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0x2020)
	_, err := h.svc.SetAutoTopup(context.Background(), deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "10", Amount: "20",
	})
	if pe := billing.AsProtocolError(err); pe == nil || pe.Status != 422 {
		t.Fatalf("enabling without a card = %v, want 422", err)
	}
	h.saveCard(t, subject, "si-x", "visa", "4242")
	_, err = h.svc.SetAutoTopup(context.Background(), deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "10", Amount: "1",
	})
	if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeAmountOutOfRange {
		t.Fatalf("an amount below the schedule minimum = %v, want %s", err, billing.CodeAmountOutOfRange)
	}
	for _, raw := range []string{"0", "0.00"} {
		_, err = h.svc.SetAutoTopup(context.Background(), deposits.SetAutoTopupRequest{
			SubjectID: subject, Enabled: true, Threshold: raw, Amount: "20",
		})
		if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeInvalidRequest {
			t.Fatalf("enabling with threshold %q = %v, want %s: the rule could never fire", raw, err, billing.CodeInvalidRequest)
		}
	}
}

func TestFeeTierPrefersThePersonalSchedule(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	pool := h.pool(t)
	personal := h.subject(t, 0x2030)
	org := h.subject(t, 0x2031)
	if _, err := pool.Exec(ctx, `UPDATE billing_subjects SET is_personal = true WHERE billing_subject_id = $1`, personal); err != nil {
		t.Fatal(err)
	}

	fs, err := h.store.ActiveFeeSchedule(ctx, "USD", h.now, true)
	if err != nil || fs.ID != "launch-usd-v1" {
		t.Fatalf("without a tier row a personal subject prices against launch-usd-v1, got %s (%v)", fs.ID, err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO fee_schedules (fee_schedule_id, version, currency, applies_to, effective_from, effective_to,
  percentage_rate, min_fee_minor, min_principal_minor, max_principal_minor, minor_unit_scale, rounding_mode, collects_tax)
VALUES ('personal-usd-v1', 1, 'USD', 'personal', 'epoch', NULL, 0.030000, 50, 500, 2500000, 2, 'half_up', false)`); err != nil {
		t.Fatalf("insert tier: %v", err)
	}
	fs, err = h.store.ActiveFeeSchedule(ctx, "USD", h.now, true)
	if err != nil || fs.ID != "personal-usd-v1" || fs.AppliesTo != "personal" {
		t.Fatalf("personal tier not preferred: %+v %v", fs, err)
	}
	fs, err = h.store.ActiveFeeSchedule(ctx, "USD", h.now, false)
	if err != nil || fs.ID != "launch-usd-v1" {
		t.Fatalf("an organization must keep the launch schedule, got %s", fs.ID)
	}
	p := h.create(t, personal, "tier-p", "100.00")
	o := h.create(t, org, "tier-o", "100.00")
	if p.Quote.FeeScheduleID != "personal-usd-v1" || p.Quote.FeeMinor != 300 {
		t.Fatalf("personal quote = %+v", p.Quote)
	}
	if o.Quote.FeeScheduleID != "launch-usd-v1" || o.Quote.FeeMinor != 550 {
		t.Fatalf("organization quote = %+v", o.Quote)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO fee_schedules (fee_schedule_id, version, currency, applies_to, effective_from, effective_to,
  percentage_rate, min_fee_minor, min_principal_minor, max_principal_minor, minor_unit_scale, rounding_mode, collects_tax)
VALUES ('personal-usd-v2', 2, 'USD', 'personal', 'epoch', NULL, 0.020000, 50, 500, 2500000, 2, 'half_up', false)`); err == nil {
		t.Fatal("two open schedules of one tier must be refused")
	}
}

func TestActivationVerbEnforcesTheTwoPhaseRule(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x2040)
	set := func(state billing.ActivationState, eff *time.Time, force bool) (billing.Wallet, error) {
		return h.store.SetActivation(ctx, billing.SetActivationCommand{
			SubjectID: subject, State: state, EffectiveAt: eff, Reason: "runbook step",
			Actor: "tokevo-billing-ops:deadbeef", Force: force, Now: h.now,
		})
	}
	if _, err := set(billing.ActivationEnforced, nil, false); billing.AsProtocolError(err).Code != billing.CodeActivationRefused {
		t.Fatalf("DISABLED -> ENFORCED = %v, want %s", err, billing.CodeActivationRefused)
	}
	future := h.now.Add(time.Hour)
	w, err := set(billing.ActivationEnforcing, &future, false)
	if err != nil || w.ActivationState != billing.ActivationEnforcing || w.ActivationEpoch != 1 {
		t.Fatalf("-> ENFORCING = %+v %v", w, err)
	}
	if _, err := set(billing.ActivationEnforced, nil, false); billing.AsProtocolError(err).Code != billing.CodeActivationRefused {
		t.Fatalf("ENFORCED before the cutover = %v, want refused", err)
	}
	h.advance(2 * time.Hour)
	w, err = set(billing.ActivationEnforced, nil, false)
	if err != nil || w.ActivationState != billing.ActivationEnforced || w.ActivationEpoch != 2 {
		t.Fatalf("ENFORCED after the cutover = %+v %v", w, err)
	}
	if n := h.countAudit(t, "wallet_activation", subject); n != 2 {
		t.Fatalf("audit rows = %d, want 2 (refusals are not audited, changes are)", n)
	}
	if detail := h.auditDetail(t, "wallet_activation", subject); !contains(detail, `"to_state": "ENFORCED"`) &&
		!contains(detail, `"to_state":"ENFORCED"`) {
		t.Fatalf("audit detail = %s", detail)
	}
	other := h.subject(t, 0x2041)
	if _, err := h.store.SetActivation(ctx, billing.SetActivationCommand{
		SubjectID: other, State: billing.ActivationEnforced, Reason: "incident", Actor: "ops", Force: true, Now: h.now,
	}); err != nil {
		t.Fatalf("forced ENFORCED = %v", err)
	}
	if _, err := h.store.SetActivation(ctx, billing.SetActivationCommand{
		SubjectID: other, State: billing.ActivationShadow, Reason: "x", Now: h.now,
	}); err == nil {
		t.Fatal("an activation change with no actor must be refused")
	}
	third := h.subject(t, 0x2042)
	w, err = h.store.SetActivation(ctx, billing.SetActivationCommand{
		SubjectID: third, State: billing.ActivationEnforcing, Reason: "runbook step", Actor: "ops", Now: h.now,
	})
	if err != nil || w.ActivationEffectiveAt == nil || !w.ActivationEffectiveAt.Equal(h.now) {
		t.Fatalf("ENFORCING without effective_at = %+v %v; want effective_at defaulted to now", w.ActivationEffectiveAt, err)
	}
	if _, err := h.store.SetActivation(ctx, billing.SetActivationCommand{
		SubjectID: third, State: billing.ActivationEnforced, Reason: "runbook step", Actor: "ops", Now: h.now,
	}); err != nil {
		t.Fatalf("ENFORCED after an undated ENFORCING must be allowed, got %v", err)
	}
}

func TestSavedCardPurchaseSettlesInTheCreateCall(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x2050)
	card := h.saveCard(t, subject, "si-buy", "visa", "4242")

	res := h.createElements(t, subject, "buy-1", "30.00", func(r *deposits.CreateRequest) {
		r.PaymentMethodID = card.ProviderPaymentMethodID
	})
	if res.Status != string(billing.PaymentSucceeded) || res.FailureCode != "" {
		t.Fatalf("saved-card purchase = %+v; want SUCCEEDED in the create call", res)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "30")

	other := h.subject(t, 0x2051)
	_, err := h.svc.Create(ctx, deposits.CreateRequest{
		SubjectID: other, ClientOpKey: "buy-foreign", Amount: "30.00", Currency: "USD",
		Mode: "elements", PaymentMethodID: card.ProviderPaymentMethodID,
	})
	if billing.AsProtocolError(err).Status != 404 {
		t.Fatalf("foreign card = %v, want 404", err)
	}

	h.stripe.setDecline(card.ProviderPaymentMethodID, "authentication_required")
	res = h.createElements(t, subject, "buy-2", "30.00", func(r *deposits.CreateRequest) {
		r.PaymentMethodID = card.ProviderPaymentMethodID
	})
	if res.Status != string(billing.PaymentFailed) || res.FailureCode != "authentication_required" || res.PaymentIntentID == "" {
		t.Fatalf("declined purchase = %+v; want FAILED with the provider's code and the intent recorded", res)
	}
	if got := h.deposit(t, res.DepositID); got.ProviderPaymentID != res.PaymentIntentID || !got.CreditedPrincipal.IsZero() {
		t.Fatalf("declined deposit row = %+v", got)
	}
	_, err = h.svc.Create(ctx, deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: "buy-3", Amount: "30.00", Currency: "USD",
		Mode: "checkout", PaymentMethodID: card.ProviderPaymentMethodID,
	})
	if billing.AsProtocolError(err).Status != 422 {
		t.Fatalf("payment_method_id in checkout mode = %v, want 422", err)
	}
	noKey := h.serviceWith(t, func(c *deposits.Config) {
		c.ClientConfigured = func(billing.ProviderName) bool { return false }
	})
	_, err = noKey.Create(ctx, deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: "buy-4", Amount: "30.00", Currency: "USD", Mode: "elements",
	})
	if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeCardEntryUnavailable {
		t.Fatalf("elements without a publishable key = %v, want %s", err, billing.CodeCardEntryUnavailable)
	}
	_ = money.Zero
	_ = fmt.Sprint
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})())
}

func TestAListBeforeTheWebhookStillLeavesADefault(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x2009)

	si, err := h.svc.CreateSetupIntent(ctx, subject, "si-race", "dev@example.test")
	if err != nil {
		t.Fatalf("create setup intent: %v", err)
	}
	card := h.stripe.attachCard(si.SetupIntentID, "visa", "4242")

	cards, err := h.svc.ListPaymentMethods(ctx, subject)
	if err != nil {
		t.Fatalf("list before webhook: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("the reconcile should have recorded the attached card, got %d", len(cards))
	}
	if !cards[0].IsDefault {
		t.Fatal("a wallet's first card must be its default even when a list, not the webhook, recorded it")
	}

	h.deliver(t, setupIntentSucceededEvent("evt_si-race", h.stripe.setupByID[si.SetupIntentID]))
	cards, err = h.svc.ListPaymentMethods(ctx, subject)
	if err != nil {
		t.Fatalf("list after webhook: %v", err)
	}
	if len(cards) != 1 || cards[0].ProviderPaymentMethodID != card.ID || !cards[0].IsDefault {
		t.Fatalf("after the webhook: %+v", cards)
	}
}

func TestAReconcileOnlyDetachesCardsItKnewAbout(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x200B)
	card := h.saveCard(t, subject, "si-snap", "visa", "4242")

	cards, err := h.store.ReconcilePaymentMethods(ctx, subject, billing.ProviderStripe, nil, nil, h.now)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(cards) != 1 || cards[0].ProviderPaymentMethodID != card.ProviderPaymentMethodID || !cards[0].IsDefault {
		t.Fatalf("a card recorded after the snapshot must survive the reconcile, got %+v", cards)
	}
	cards, err = h.store.ReconcilePaymentMethods(ctx, subject, billing.ProviderStripe, nil, []string{card.ProviderPaymentMethodID}, h.now)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(cards) != 0 {
		t.Fatalf("a card the snapshot knew and the provider dropped must be detached, got %+v", cards)
	}
}

func TestAFailedProviderDetachLeavesTheCardAttached(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x200C)
	first := h.saveCard(t, subject, "si-fail", "visa", "4242")

	h.stripe.mu.Lock()
	h.stripe.failDetaches = 1
	h.stripe.mu.Unlock()
	if _, err := h.svc.DetachPaymentMethod(ctx, subject, first.PaymentMethodID); err == nil {
		t.Fatal("a provider outage during detach must surface, not be swallowed")
	}
	cards, err := h.svc.ListPaymentMethods(ctx, subject)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(cards) != 1 || cards[0].PaymentMethodID != first.PaymentMethodID || !cards[0].IsDefault {
		t.Fatalf("after a failed provider detach the card must still be attached and default, got %+v", cards)
	}
	if h.stripe.cardsByID[first.ProviderPaymentMethodID].CustomerID == "" {
		t.Fatal("the fake detached the card despite answering an outage")
	}
	res, err := h.svc.DetachPaymentMethod(ctx, subject, first.PaymentMethodID)
	if err != nil || res.Detached.Attached() {
		t.Fatalf("retry = %+v, %v; want the card detached", res, err)
	}
	if h.stripe.cardsByID[first.ProviderPaymentMethodID].CustomerID != "" {
		t.Fatal("the retry must detach the card at the provider")
	}
}

func TestAutoTopupCanAlwaysBeDisabled(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x200A)
	h.saveCard(t, subject, "si-off", "visa", "4242")

	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "5.00", Amount: "25.00",
	}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	armed, err := h.svc.ReadAutoTopup(ctx, subject)
	if err != nil {
		t.Fatalf("read policy: %v", err)
	}
	got, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: false, Threshold: "0", Amount: "0",
	})
	if err != nil {
		t.Fatalf("disabling with zeroed figures must be accepted, got: %v", err)
	}
	if got.Enabled {
		t.Fatal("auto top-up is still enabled after being switched off")
	}
	if got.Threshold.String() != armed.Threshold.String() || got.Amount.String() != armed.Amount.String() {
		t.Fatalf("disabling wiped the stored figures: %s/%s, want %s/%s",
			got.Threshold, got.Amount, armed.Threshold, armed.Amount)
	}
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "5.00", Amount: "0.01",
	}); err == nil {
		t.Fatal("enabling below the fee schedule's minimum must still be refused")
	}
}

func TestSavedCardPurchaseAcceptsEitherCardIdentifier(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x200B)
	card := h.saveCard(t, subject, "si-both", "visa", "4242")
	if card.PaymentMethodID == "" || card.ProviderPaymentMethodID == "" {
		t.Fatalf("the saved card needs both identifiers: %+v", card)
	}

	for _, tc := range []struct{ name, id string }{
		{"our payment_method_id", card.PaymentMethodID},
		{"the provider's pm_ id", card.ProviderPaymentMethodID},
	} {
		res := h.createElements(t, subject, "buy-"+tc.name, "30.00", func(r *deposits.CreateRequest) {
			r.PaymentMethodID = tc.id
		})
		if res.DepositKind != string(billing.DepositKindElements) {
			t.Fatalf("%s: kind = %q", tc.name, res.DepositKind)
		}
		pi := h.stripe.intentsByID[res.PaymentIntentID]
		if pi == nil {
			t.Fatalf("%s: no intent recorded for %s", tc.name, res.PaymentIntentID)
		}
		if pi.PaymentMethodID != card.ProviderPaymentMethodID {
			t.Errorf("%s: the provider got payment method %q, want %q",
				tc.name, pi.PaymentMethodID, card.ProviderPaymentMethodID)
		}
	}

	other := h.subject(t, 0x200C)
	for _, id := range []string{card.PaymentMethodID, card.ProviderPaymentMethodID} {
		_, err := h.svc.Create(ctx, deposits.CreateRequest{
			SubjectID: other, ClientOpKey: "foreign-" + id, Amount: "30.00",
			Currency: "USD", Mode: "elements", PaymentMethodID: id,
		})
		if pe := billing.AsProtocolError(err); pe == nil || pe.Status != 404 {
			t.Errorf("a foreign card by %q = %v, want 404", id, err)
		}
	}
}

func TestAnAutoTopupThatStoppedQualifyingIsRefusedAtTheClaim(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x200D)
	card := h.saveCard(t, subject, "si-elig", "visa", "4242")
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "5", Amount: "20",
	}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: false,
	}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	intentsBefore, _, _, _, _ := h.stripe.selfServeCounts()
	_, err := h.svc.Create(ctx, deposits.CreateRequest{
		SubjectID:       subject,
		ClientOpKey:     billing.AutoTopupClientKey("wallet", 1),
		Amount:          "20",
		Currency:        "USD",
		Kind:            billing.DepositKindAutoTopup,
		PaymentMethodID: card.ProviderPaymentMethodID,
		OffSession:      true,
	})
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != billing.CodeAutoTopupNotEligible {
		t.Fatalf("an unattended charge for a wallet whose auto top-up is off = %v; want %s", err,
			billing.CodeAutoTopupNotEligible)
	}
	if intentsAfter, _, _, _, _ := h.stripe.selfServeCounts(); intentsAfter != intentsBefore {
		t.Fatal("the provider was asked to charge a card the customer had just withdrawn consent for")
	}
	if _, err := h.svc.Create(ctx, deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: "own-purchase", Amount: "20", Currency: "USD",
		Mode: "elements", PaymentMethodID: card.ProviderPaymentMethodID,
	}); err != nil {
		t.Fatalf("a customer's own saved-card purchase must not be gated by the auto top-up policy: %v", err)
	}
}

package billing

import (
	"math/rand"
	"testing"
	"time"

	"tokevo/billing/internal/domain/money"
)

var allPaymentStatuses = []PaymentStatus{
	PaymentCreated, PaymentCheckoutCreated, PaymentProcessing,
	PaymentRequiresAction, PaymentSucceeded, PaymentFailed, PaymentCancelled,
}

func TestPaymentStatusTransitionTable(t *testing.T) {
	legal := map[PaymentStatus][]PaymentStatus{
		PaymentCreated: {
			PaymentCheckoutCreated, PaymentProcessing, PaymentRequiresAction,
			PaymentSucceeded, PaymentFailed, PaymentCancelled,
		},
		PaymentCheckoutCreated: {
			PaymentProcessing, PaymentRequiresAction,
			PaymentSucceeded, PaymentFailed, PaymentCancelled,
		},
		PaymentProcessing: {
			PaymentRequiresAction, PaymentSucceeded, PaymentFailed, PaymentCancelled,
		},
		PaymentRequiresAction: {
			PaymentProcessing, PaymentSucceeded, PaymentFailed, PaymentCancelled,
		},
		PaymentFailed:    {PaymentSucceeded},
		PaymentCancelled: {PaymentSucceeded},
		PaymentSucceeded: {},
	}
	for _, from := range allPaymentStatuses {
		allowed := map[PaymentStatus]bool{from: true}
		for _, to := range legal[from] {
			allowed[to] = true
		}
		for _, to := range allPaymentStatuses {
			got := CanTransition(from, to)
			if got != allowed[to] {
				t.Errorf("CanTransition(%s, %s) = %v, want %v", from, to, got, allowed[to])
			}
		}
	}
}

func TestTransitionsAreMonotoneUnderAnyEventOrder(t *testing.T) {
	rng := rand.New(rand.NewSource(20260823))
	for trial := 0; trial < 4000; trial++ {
		current := PaymentCreated
		reachedSucceeded := false
		for step := 0; step < 12; step++ {
			proposed := allPaymentStatuses[rng.Intn(len(allPaymentStatuses))]
			before := current
			beforeRank, _ := paymentStatusRank(before)

			if !CanTransition(before, proposed) {
				if current != before {
					t.Fatalf("a refused transition %s -> %s changed the status to %s",
						before, proposed, current)
				}
				continue
			}
			current = proposed
			afterRank, _ := paymentStatusRank(current)

			if afterRank < beforeRank {
				t.Fatalf("rank decreased: %s (%d) -> %s (%d)", before, beforeRank, current, afterRank)
			}
			if reachedSucceeded && current != PaymentSucceeded {
				t.Fatalf("SUCCEEDED was regressed to %s", current)
			}
			if current == PaymentSucceeded {
				reachedSucceeded = true
			}
		}
	}
}

func TestUnknownStatusIsNeverTransitionable(t *testing.T) {
	unknown := PaymentStatus("PARTIALLY_REFUNDED_PENDING_REVIEW")
	if unknown.Valid() {
		t.Fatal("an unknown status must not validate")
	}
	for _, known := range allPaymentStatuses {
		if CanTransition(known, unknown) {
			t.Errorf("CanTransition(%s, unknown) must be false", known)
		}
		if CanTransition(unknown, known) {
			t.Errorf("CanTransition(unknown, %s) must be false", known)
		}
	}
}

func TestTerminalIsExactlyTheThreeEndStates(t *testing.T) {
	want := map[PaymentStatus]bool{
		PaymentSucceeded: true, PaymentFailed: true, PaymentCancelled: true,
	}
	for _, s := range allPaymentStatuses {
		if s.IsTerminal() != want[s] {
			t.Errorf("%s.IsTerminal() = %v, want %v", s, s.IsTerminal(), want[s])
		}
	}
}

func TestNonterminalRespectsAManualClose(t *testing.T) {
	closed := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	d := Deposit{PaymentStatus: PaymentCheckoutCreated}
	if !d.Nonterminal() {
		t.Fatal("an open checkout is nonterminal")
	}
	d.ManuallyClosedAt = &closed
	if d.Nonterminal() {
		t.Fatal("a manually closed deposit must leave the sweep")
	}
	if d.PaymentStatus != PaymentCheckoutCreated {
		t.Fatal("a manual close must not rewrite the provider's status")
	}
}

func TestDisplayStatusDistinguishesPaidFromCredited(t *testing.T) {
	credited := time.Now().UTC()
	cases := []struct {
		name string
		dep  Deposit
		want string
	}{
		{"open checkout", Deposit{PaymentStatus: PaymentCheckoutCreated}, "pending"},
		{"paid, not yet credited", Deposit{PaymentStatus: PaymentSucceeded}, "paid_pending_credit"},
		{"credited", Deposit{
			PaymentStatus:     PaymentSucceeded,
			CreditedPrincipal: money.MustParse("25.00"),
			CreditedAt:        &credited,
		}, "credited"},
		{"fully refunded", Deposit{
			PaymentStatus:     PaymentSucceeded,
			CreditedPrincipal: money.MustParse("25.00"),
			RefundedTotal:     money.MustParse("25.00"),
		}, "refunded"},
		{"partially refunded", Deposit{
			PaymentStatus:     PaymentSucceeded,
			CreditedPrincipal: money.MustParse("25.00"),
			RefundedTotal:     money.MustParse("10.00"),
		}, "partially_refunded"},
		{"charged back", Deposit{
			PaymentStatus:      PaymentSucceeded,
			CreditedPrincipal:  money.MustParse("25.00"),
			ReversedTotal:      money.MustParse("25.00"),
			ReversibleExposure: money.MustParse("0"),
		}, "charged_back"},
		{"partially charged back", Deposit{
			PaymentStatus:      PaymentSucceeded,
			CreditedPrincipal:  money.MustParse("25.00"),
			ReversedTotal:      money.MustParse("10.00"),
			ReversibleExposure: money.MustParse("15.00"),
		}, "partially_charged_back"},
		{"charged back then won", Deposit{
			PaymentStatus:            PaymentSucceeded,
			CreditedPrincipal:        money.MustParse("25.00"),
			ReversedTotal:            money.MustParse("25.00"),
			ReversalCompensatedTotal: money.MustParse("25.00"),
			ReversibleExposure:       money.MustParse("25.00"),
		}, "credited"},
		{"refunded then charged back", Deposit{
			PaymentStatus:     PaymentSucceeded,
			CreditedPrincipal: money.MustParse("25.00"),
			RefundedTotal:     money.MustParse("25.00"),
		}, "refunded"},
		{"declined", Deposit{PaymentStatus: PaymentFailed}, "failed"},
		{"abandoned", Deposit{PaymentStatus: PaymentCancelled}, "cancelled"},
		{"closed by an operator", Deposit{
			PaymentStatus:    PaymentCheckoutCreated,
			ManuallyClosedAt: &credited,
		}, "closed"},
	}
	for _, tc := range cases {
		if got := tc.dep.DisplayStatus(); got != tc.want {
			t.Errorf("%s: DisplayStatus() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPurchaseRequestHashSeparatesTerms(t *testing.T) {
	base := HashPurchaseRequest("USD", 2500)
	if base == "" || len(base) != 64 {
		t.Fatalf("hash is not a sha256 hex digest: %q", base)
	}
	if HashPurchaseRequest("usd", 2500) != base {
		t.Error("currency case must not change the hash: it is normalised")
	}
	if HashPurchaseRequest("USD", 2501) == base {
		t.Error("a different amount must change the hash — this is the 409")
	}
	if HashPurchaseRequest("EUR", 2500) == base {
		t.Error("a different currency must change the hash")
	}
	if HashPurchaseRequest("USD", 25002) == HashPurchaseRequest("USD2", 5002) {
		t.Error("the hash encoding is ambiguous across field boundaries")
	}
}

func TestPurchaseRequestTermsHashCoversTheSelfServeFields(t *testing.T) {
	base := PurchaseRequestTerms{Currency: "usd", PrincipalMinor: 2500, Kind: DepositKindElements,
		PaymentMethodID: "pm_a", SavePaymentMethod: true}
	h := HashPurchaseRequestTerms(base)
	if len(h) != 64 {
		t.Fatalf("hash is not a sha256 hex digest: %q", h)
	}
	if HashPurchaseRequestTerms(base) != h {
		t.Error("the hash must be deterministic")
	}
	up := base
	up.Currency = "USD"
	if HashPurchaseRequestTerms(up) != h {
		t.Error("currency case must not change the hash")
	}
	padded := base
	padded.PaymentMethodID = " pm_a "
	if HashPurchaseRequestTerms(padded) != h {
		t.Error("surrounding whitespace on the card id must not change the hash")
	}
	variants := map[string]PurchaseRequestTerms{
		"principal": {Currency: "usd", PrincipalMinor: 2501, Kind: DepositKindElements, PaymentMethodID: "pm_a", SavePaymentMethod: true},
		"card":      {Currency: "usd", PrincipalMinor: 2500, Kind: DepositKindElements, PaymentMethodID: "pm_b", SavePaymentMethod: true},
		"save":      {Currency: "usd", PrincipalMinor: 2500, Kind: DepositKindElements, PaymentMethodID: "pm_a"},
		"session":   {Currency: "usd", PrincipalMinor: 2500, Kind: DepositKindElements, PaymentMethodID: "pm_a", SavePaymentMethod: true, OffSession: true},
		"kind":      {Currency: "usd", PrincipalMinor: 2500, Kind: DepositKindCheckout, PaymentMethodID: "pm_a", SavePaymentMethod: true},
	}
	for name, v := range variants {
		if HashPurchaseRequestTerms(v) == h {
			t.Errorf("a different %s must change the hash", name)
		}
	}
	plain := PurchaseRequestTerms{Currency: "USD", PrincipalMinor: 2500}
	if HashPurchaseRequestTerms(plain) == HashPurchaseRequest("USD", 2500) {
		t.Error("the intent-anchored hash must not collide with the checkout hash")
	}
}

func TestStripeIdempotencyKeysAreNamespacedAndDeterministic(t *testing.T) {
	if got := CustomerIdempotencyKey("w-1"); got != "wallet:w-1:customer:v1" {
		t.Errorf("customer key = %q, want the plan's wallet:<id>:customer:v1", got)
	}
	if first, second := CustomerIdempotencyKey("w-1"), CustomerIdempotencyKey("w-1"); first != second {
		t.Error("the customer key must be deterministic")
	}
	if CheckoutIdempotencyKey("d-1") == CustomerIdempotencyKey("d-1") {
		t.Error("the checkout and customer key namespaces must not collide")
	}
	if CheckoutIdempotencyKey("d-1") == CheckoutIdempotencyKey("d-2") {
		t.Error("two deposits must not share a checkout idempotency key")
	}
}

func TestDepositCreditCommandConverges(t *testing.T) {
	want := "deposit:dep-1:credit"
	if got := DepositCreditCommand("dep-1"); got != want {
		t.Errorf("command = %q, want %q", got, want)
	}
	if DepositCreditCommand("dep-1") == DepositCreditCommand("dep-2") {
		t.Error("two deposits must not share a settlement command")
	}
}

func TestInboxBackoffIsCapped(t *testing.T) {
	prev := time.Duration(0)
	for attempts := 1; attempts <= 30; attempts++ {
		d := InboxBackoff(attempts)
		if d < prev {
			t.Fatalf("backoff decreased at attempt %d: %s after %s", attempts, d, prev)
		}
		if d > 15*time.Minute {
			t.Fatalf("backoff exceeded the cap at attempt %d: %s", attempts, d)
		}
		prev = d
	}
	if InboxBackoff(30) != 15*time.Minute {
		t.Errorf("the backoff should sit at its cap by attempt 30, got %s", InboxBackoff(30))
	}
}

func TestStuckIgnoresState(t *testing.T) {
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	old := now.Add(-2 * time.Hour)
	for _, st := range []InboxState{InboxReceived, InboxProcessing, InboxFailed} {
		ev := PaymentEvent{State: st, ReceivedAt: old}
		if !ev.Stuck(now, time.Hour) {
			t.Errorf("a 2h-old %s event must count as stuck", st)
		}
	}
	if (PaymentEvent{State: InboxProcessed, ReceivedAt: old}).Stuck(now, time.Hour) {
		t.Error("a processed event is never stuck")
	}
	if (PaymentEvent{State: InboxFailed, ReceivedAt: now}).Stuck(now, time.Hour) {
		t.Error("a fresh failure is not yet stuck")
	}
}

func TestCapabilityTokenFailsClosed(t *testing.T) {
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)

	token, hash, err := NewCapabilityToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(hash) != 64 {
		t.Fatalf("hash is not 64 hex chars: %q", hash)
	}
	if token == hash {
		t.Fatal("the plaintext must not be the stored value")
	}
	if err := VerifyCapabilityToken(hash, &future, token, now); err != nil {
		t.Fatalf("a live token must verify: %v", err)
	}

	cases := map[string]struct {
		hash      string
		expiry    *time.Time
		presented string
	}{
		"no stored hash":     {"", &future, token},
		"no presented token": {hash, &future, ""},
		"no expiry stored":   {hash, nil, token},
		"expired":            {hash, &past, token},
		"wrong token":        {hash, &future, "not-the-token"},
	}
	for name, tc := range cases {
		if err := VerifyCapabilityToken(tc.hash, tc.expiry, tc.presented, now); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}

	other, otherHash, err := NewCapabilityToken()
	if err != nil {
		t.Fatal(err)
	}
	if other == token || otherHash == hash {
		t.Fatal("capability tokens must be unpredictable")
	}
	if VerifyCapabilityToken(hash, &future, other, now).Error() !=
		VerifyCapabilityToken("", &future, token, now).Error() {
		t.Error("a wrong token and a missing hash must produce the SAME refusal")
	}
}

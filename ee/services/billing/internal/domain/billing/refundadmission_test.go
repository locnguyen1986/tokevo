package billing

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func refundableFixture() RefundAdmission {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	refundable := now.Add(time.Hour)
	principal := money.MustParse("25.00")
	dep := Deposit{
		DepositID:          "11111111-1111-1111-1111-111111111111",
		PaymentStatus:      PaymentSucceeded,
		CreditedPrincipal:  principal,
		ReversibleExposure: principal,
		ProviderChargeID:   "ch_admission",
		ProviderPaymentID:  "pi_admission",
		Quote: FeeQuote{
			Currency: "USD", PrincipalMinor: 2500, FeeMinor: 138, GrossMinor: 2638,
			PrincipalAmount: principal,
		},
	}
	lot := Grant{
		GrantID:         "22222222-2222-2222-2222-222222222222",
		Kind:            GrantPurchased,
		SourceKey:       dep.DepositID,
		Original:        principal,
		Remaining:       principal,
		RefundableUntil: &refundable,
		CreatedAt:       now.Add(-time.Minute),
	}
	return RefundAdmission{
		Deposit:              dep,
		Lot:                  lot,
		RequestedAmount:      principal,
		RequestedAmountMinor: 2500,
		Now:                  now,
	}
}

func hasCondition(conditions []string, want string) bool {
	for _, c := range conditions {
		if c == want {
			return true
		}
	}
	return false
}

func TestTheRefundableFixtureIsAdmissible(t *testing.T) {
	if got := CheckRefundAdmission(refundableFixture()); len(got) > 0 {
		t.Fatalf("the fixture must be refundable, refused with %v", got)
	}
}

func TestRefundAdmissionAccumulatesEveryCondition(t *testing.T) {
	a := refundableFixture()
	a.Deposit.ProviderChargeID = ""
	a.WalletFrozen = true
	a.OutstandingDebt = money.MustParse("5.00")
	a.ActiveAuthorizationHolds = money.MustParse("1.00")
	a.Deposit.DebtRepaidAmount = money.MustParse("2.00")

	got := CheckRefundAdmission(a)
	for _, want := range []string{
		billingcontract.RefundR3NoActiveHolds,
		billingcontract.RefundR6NotFrozen,
		billingcontract.RefundR7NoDebt,
		billingcontract.RefundR8NoDebtRepayment,
		RefundB4bDepositHasCharge,
	} {
		if !hasCondition(got, want) {
			t.Errorf("the refusal must name %s; it named %v", want, got)
		}
	}
	if len(got) < 5 {
		t.Fatalf("expected every simultaneous failure, got %v", got)
	}
}

func TestRefundAdmissionDepositConditions(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*RefundAdmission)
		want   string
	}{
		{
			name:   "never credited",
			mutate: func(a *RefundAdmission) { a.Deposit.CreditedPrincipal = 0; a.Deposit.ReversibleExposure = 0 },
			want:   RefundB4bDepositCredited,
		},
		{
			name:   "partly reversed already",
			mutate: func(a *RefundAdmission) { a.Deposit.ReversibleExposure = money.MustParse("10.00") },
			want:   RefundB4bDepositNotReversed,
		},
		{
			name:   "the request is not the quoted principal",
			mutate: func(a *RefundAdmission) { a.RequestedAmountMinor = 2638 },
			want:   RefundB4bAmountEqualsQuote,
		},
		{
			name:   "no charge bound",
			mutate: func(a *RefundAdmission) { a.Deposit.ProviderChargeID = "" },
			want:   RefundB4bDepositHasCharge,
		},
		{
			name:   "a blank charge is not a charge",
			mutate: func(a *RefundAdmission) { a.Deposit.ProviderChargeID = "   " },
			want:   RefundB4bDepositHasCharge,
		},
		{
			name:   "the lot belongs to another deposit",
			mutate: func(a *RefundAdmission) { a.Lot.SourceKey = "someone-else" },
			want:   RefundB4bGrantBelongsDeposit,
		},
		{
			name:   "the lot is not a purchase",
			mutate: func(a *RefundAdmission) { a.Lot.Kind = GrantPromotional },
			want:   RefundB4bGrantBelongsDeposit,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := refundableFixture()
			tc.mutate(&a)
			if got := CheckRefundAdmission(a); !hasCondition(got, tc.want) {
				t.Fatalf("expected %s, got %v", tc.want, got)
			}
		})
	}
}

func TestCheckRefundDepositConditionsStandsAlone(t *testing.T) {
	a := refundableFixture()
	a.Deposit.CreditedPrincipal = 0
	a.Deposit.ReversibleExposure = 0
	a.Deposit.ProviderChargeID = ""

	got := CheckRefundDepositConditions(a.Deposit, a.RequestedAmount, a.RequestedAmountMinor)
	for _, want := range []string{RefundB4bDepositCredited, RefundB4bDepositHasCharge} {
		if !hasCondition(got, want) {
			t.Errorf("expected %s among %v", want, got)
		}
	}
}

func refundRequestFixture(dep Deposit) RefundPaymentInput {
	return RefundPaymentInput{
		RefundOrderID:   "33333333-3333-3333-3333-333333333333",
		DepositID:       dep.DepositID,
		ChargeID:        dep.ProviderChargeID,
		PaymentIntentID: dep.ProviderPaymentID,
		AmountMinor:     dep.Quote.PrincipalMinor,
		Currency:        dep.Quote.Currency,
		Reason:          RefundReasonRequestedByCustomer,
		IdempotencyKey:  RefundIdempotencyKey("33333333-3333-3333-3333-333333333333"),
	}
}

func bindingFor(dep Deposit, in RefundPaymentInput) RefundRequestBinding {
	return RefundRequestBinding{
		RefundOrderID:  in.RefundOrderID,
		DepositID:      dep.DepositID,
		AmountMinor:    dep.Quote.PrincipalMinor,
		Currency:       dep.Quote.Currency,
		Reason:         RefundReasonRequestedByCustomer,
		IdempotencyKey: RefundIdempotencyKey(in.RefundOrderID),
	}
}

func TestDecodeRefundRequestAcceptsTheHonestBody(t *testing.T) {
	dep := refundableFixture().Deposit
	in := refundRequestFixture(dep)
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	got, derr := DecodeRefundRequest(body, bindingFor(dep, in))
	if derr != nil {
		t.Fatalf("an honest body must decode: %v", derr)
	}
	if aerr := got.AgreesWithDeposit(dep); aerr != nil {
		t.Fatalf("an honest body must agree with its deposit: %v", aerr)
	}
}

func TestDecodeRefundRequestRefusesEveryDrift(t *testing.T) {
	dep := refundableFixture().Deposit
	cases := []struct {
		name   string
		mutate func(*RefundPaymentInput)
		want   string
	}{
		{
			name:   "the gross instead of the principal",
			mutate: func(in *RefundPaymentInput) { in.AmountMinor = dep.Quote.GrossMinor },
			want:   "amount",
		},
		{
			name:   "an amount from nowhere",
			mutate: func(in *RefundPaymentInput) { in.AmountMinor = 2638 },
			want:   "amount",
		},
		{
			name:   "another deposit",
			mutate: func(in *RefundPaymentInput) { in.DepositID = "44444444-4444-4444-4444-444444444444" },
			want:   "deposit",
		},
		{
			name:   "another order",
			mutate: func(in *RefundPaymentInput) { in.RefundOrderID = "55555555-5555-5555-5555-555555555555" },
			want:   "refund order",
		},
		{
			name:   "a drifting currency",
			mutate: func(in *RefundPaymentInput) { in.Currency = "EUR" },
			want:   "currency",
		},
		{
			name:   "a key the row does not record",
			mutate: func(in *RefundPaymentInput) { in.IdempotencyKey = "refund:someone-else:v1" },
			want:   "idempotency key",
		},
		{
			name:   "the provider reason that blocks a card",
			mutate: func(in *RefundPaymentInput) { in.Reason = "fraudulent" },
			want:   "provider reason",
		},
		{
			name:   "no provider reason at all",
			mutate: func(in *RefundPaymentInput) { in.Reason = "" },
			want:   "provider reason",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := refundRequestFixture(dep)
			want := bindingFor(dep, in)
			tc.mutate(&in)
			body, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			_, derr := DecodeRefundRequest(body, want)
			if derr == nil {
				t.Fatalf("a body naming a different %s must be refused", tc.want)
			}
			if !strings.Contains(derr.Error(), tc.want) {
				t.Fatalf("the refusal should name the %s, got %v", tc.want, derr)
			}
		})
	}
}

func TestDecodeRefundRequestRefusesAnAbsentBody(t *testing.T) {
	want := RefundRequestBinding{RefundOrderID: "66666666-6666-6666-6666-666666666666"}
	if _, err := DecodeRefundRequest(nil, want); err == nil {
		t.Fatal("an absent provider request must be refused")
	}
	if _, err := DecodeRefundRequest([]byte("{not json"), want); err == nil {
		t.Fatal("an unparseable provider request must be refused")
	}
}

func TestAgreesWithDepositRefusesTheWrongProviderObjects(t *testing.T) {
	dep := refundableFixture().Deposit
	other := dep
	other.DepositID = "77777777-7777-7777-7777-777777777777"
	other.ProviderChargeID = "ch_somebody_else"
	other.ProviderPaymentID = "pi_somebody_else"

	in := refundRequestFixture(dep)
	in.ChargeID = other.ProviderChargeID
	if err := in.AgreesWithDeposit(dep); err == nil {
		t.Fatal("a body naming another deposit's charge must be refused")
	} else if !strings.Contains(err.Error(), "charge") {
		t.Fatalf("the refusal should name the charge, got %v", err)
	}

	in = refundRequestFixture(dep)
	in.PaymentIntentID = other.ProviderPaymentID
	if err := in.AgreesWithDeposit(dep); err == nil {
		t.Fatal("a body naming another deposit's payment intent must be refused")
	}

	in = refundRequestFixture(dep)
	in.ChargeID = ""
	if err := in.AgreesWithDeposit(dep); err == nil {
		t.Fatal("a body naming no charge at all must be refused")
	}

	chargeless := dep
	chargeless.ProviderChargeID = ""
	blank := refundRequestFixture(chargeless)
	if err := blank.AgreesWithDeposit(chargeless); err == nil {
		t.Fatal("a chargeless deposit must not carry a refund request")
	}
}

func TestProviderRefundStatusPredicates(t *testing.T) {
	cases := []struct {
		state               RefundState
		succeeded, terminal bool
	}{
		{RefundSucceeded, true, true},
		{RefundFailed, false, true},
		{RefundCanceled, false, true},
		{RefundPending, false, false},
		{"", false, false},
		{RefundState("a_state_from_the_future"), false, false},
	}
	for _, tc := range cases {
		r := ProviderRefund{Status: "succeeded", State: tc.state}
		if got := r.SucceededStatus(); got != tc.succeeded {
			t.Errorf("SucceededStatus(state %q) = %v, want %v", tc.state, got, tc.succeeded)
		}
		if got := r.TerminalStatus(); got != tc.terminal {
			t.Errorf("TerminalStatus(state %q) = %v, want %v", tc.state, got, tc.terminal)
		}
	}
	if r := (ProviderRefund{Status: "succeeded"}); r.SucceededStatus() || r.TerminalStatus() {
		t.Fatal("a refund whose adapter mapped no state must read as in flight, whatever its raw word")
	}
}

func TestNamesRefundOrder(t *testing.T) {
	const order = "88888888-8888-8888-8888-888888888888"
	tagged := ProviderRefund{Metadata: map[string]string{RefundOrderMetadataKey: order}}
	if !tagged.NamesRefundOrder(order) {
		t.Error("a refund tagged with the order must name it")
	}
	if tagged.NamesRefundOrder("another-order") {
		t.Error("a tag for another order must not match")
	}
	if (ProviderRefund{}).NamesRefundOrder(order) {
		t.Error("an untagged refund must not match")
	}
	if tagged.NamesRefundOrder("") {
		t.Error("an empty order id must never match")
	}
}

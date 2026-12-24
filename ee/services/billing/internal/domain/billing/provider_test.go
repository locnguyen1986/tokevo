package billing

import (
	"context"
	"testing"
	"time"
)

func TestProviderKeyLeavesStripeHistoryUntouched(t *testing.T) {
	if got := ProviderKey(ProviderStripe, "du_123"); got != "du_123" {
		t.Fatalf("stripe key = %q, want the bare id", got)
	}
	if got := ProviderKey("", "du_123"); got != "du_123" {
		t.Fatalf("an unnamed provider (a row written before the column) keys as stripe, got %q", got)
	}
	if got := ProviderKey(ProviderAirwallex, "dsp_123"); got != "airwallex:dsp_123" {
		t.Fatalf("airwallex key = %q", got)
	}
	if got := ProviderKey(ProviderAirwallex, "  "); got != "" {
		t.Fatalf("an empty id stays empty, got %q", got)
	}
	if ProviderKey(ProviderStripe, "x") == ProviderKey(ProviderAirwallex, "x") {
		t.Fatal("two providers collided on one key")
	}
}

func TestSplitProviderKeyIsTheInverse(t *testing.T) {
	for _, tc := range []struct {
		key      string
		provider ProviderName
		id       string
	}{
		{"du_123", ProviderStripe, "du_123"},
		{"airwallex:dsp_1", ProviderAirwallex, "dsp_1"},
		{"airwallex:discovery:dsp_1:17", ProviderAirwallex, "discovery:dsp_1:17"},
		{"paypal:x", ProviderStripe, "paypal:x"},
		{"", ProviderStripe, ""},
	} {
		p, id := SplitProviderKey(tc.key)
		if p != tc.provider || id != tc.id {
			t.Errorf("SplitProviderKey(%q) = (%q, %q), want (%q, %q)", tc.key, p, id, tc.provider, tc.id)
		}
	}
	for _, p := range KnownProviders() {
		for _, id := range []string{"a", "evt_1", "b:c"} {
			gotP, gotID := SplitProviderKey(ProviderKey(p, id))
			if gotP != p || gotID != id {
				t.Errorf("round trip (%q, %q) = (%q, %q)", p, id, gotP, gotID)
			}
		}
	}
}

type fakeProvider struct {
	PaymentProvider
	name      ProviderName
	available bool
}

func (f fakeProvider) Name() ProviderName                 { return f.name }
func (f fakeProvider) Capabilities() ProviderCapabilities { return ProviderCapabilities{} }

type listingWithoutDiscoverer struct{ fakeProvider }

func (listingWithoutDiscoverer) Capabilities() ProviderCapabilities {
	return ProviderCapabilities{DisputeListingByTime: true}
}

type availabilityProvider struct{ fakeProvider }

func (a availabilityProvider) Available() bool { return a.available }

func TestRegistryRefusesAnUnnamedOrUnconfiguredDefault(t *testing.T) {
	stripe := fakeProvider{name: ProviderStripe}
	if _, err := NewProviderRegistry("", stripe); err == nil {
		t.Fatal("a configured provider with no default must refuse")
	}
	if _, err := NewProviderRegistry(ProviderAirwallex, stripe); err == nil {
		t.Fatal("a default naming an unconfigured provider must refuse")
	}
	if _, err := NewProviderRegistry(ProviderStripe, stripe, fakeProvider{name: ProviderStripe}); err == nil {
		t.Fatal("registering one provider twice must refuse")
	}
	if _, err := NewProviderRegistry(ProviderStripe, fakeProvider{name: "paypal"}); err == nil {
		t.Fatal("an adapter reporting an unknown name must refuse")
	}
	if _, err := NewProviderRegistry(ProviderAirwallex, listingWithoutDiscoverer{fakeProvider{name: ProviderAirwallex}}); err == nil {
		t.Fatal("an adapter declaring DisputeListingByTime without DiscoverDisputes must refuse boot")
	}
	empty, err := NewProviderRegistry("")
	if err != nil {
		t.Fatal(err)
	}
	if empty.Len() != 0 {
		t.Fatal("empty registry has members")
	}
	if _, err := empty.Default(); err == nil {
		t.Fatal("an empty registry has no default")
	}
	if _, err := NewProviderRegistry(ProviderStripe); err == nil {
		t.Fatal("a default with no configured provider must refuse")
	}
}

func TestRegistryNeverFallsBackToTheDefault(t *testing.T) {
	r, err := NewProviderRegistry(ProviderStripe, fakeProvider{name: ProviderStripe})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(ProviderAirwallex); err == nil {
		t.Fatal("an unconfigured provider must be refused")
	} else if pe := AsProtocolError(err); pe == nil || pe.Code != CodeProviderNotConfigured || !pe.Terminal {
		t.Fatalf("refusal = %v, want a terminal %s", err, CodeProviderNotConfigured)
	}
	if _, err := r.Get(""); err == nil {
		t.Fatal("an empty provider name must be refused, not defaulted")
	}
	if got, err := r.Get(ProviderStripe); err != nil || got.Name() != ProviderStripe {
		t.Fatalf("Get(stripe) = %v, %v", got, err)
	}
	if r.DefaultName() != ProviderStripe {
		t.Fatalf("default = %q", r.DefaultName())
	}
}

func TestRegistryReportsAnUnavailableAdapterAs503(t *testing.T) {
	down := availabilityProvider{fakeProvider{name: ProviderAirwallex, available: false}}
	r, err := NewProviderRegistry(ProviderStripe, fakeProvider{name: ProviderStripe}, down)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(ProviderAirwallex); err == nil {
		t.Fatal("an unavailable adapter must refuse")
	} else if pe := AsProtocolError(err); pe == nil || pe.Status != 503 || !pe.Retryable {
		t.Fatalf("refusal = %v, want a retryable 503", err)
	}
	if !r.Has(ProviderAirwallex) {
		t.Fatal("an unavailable adapter is still configured")
	}
	if _, err := r.Get(ProviderStripe); err != nil {
		t.Fatalf("the other provider keeps serving: %v", err)
	}
	if names := r.Names(); len(names) != 2 || names[0] != ProviderAirwallex || names[1] != ProviderStripe {
		t.Fatalf("names = %v", names)
	}
}

func TestMappedEnumsAnswerTheDomainsQuestions(t *testing.T) {
	for state, want := range map[PaymentIntentState]PaymentStatus{
		PaymentIntentSucceeded:             PaymentSucceeded,
		PaymentIntentCanceled:              PaymentCancelled,
		PaymentIntentFailed:                PaymentFailed,
		PaymentIntentRequiresAction:        PaymentRequiresAction,
		PaymentIntentRequiresPaymentMethod: PaymentCheckoutCreated,
		PaymentIntentProcessing:            PaymentProcessing,
		"":                                 PaymentProcessing,
	} {
		if got := state.PaymentStatus(); got != want {
			t.Errorf("%q.PaymentStatus() = %q, want %q", state, got, want)
		}
	}
	pi := PaymentIntent{Status: "succeeded"}
	if pi.Succeeded() || pi.RequiresAction() {
		t.Fatal("an intent with no mapped state answers neither predicate, whatever its raw word")
	}
	pi.State = PaymentIntentRequiresAction
	if !pi.RequiresAction() || pi.Succeeded() {
		t.Fatal("requires_action is what the browser has to finish")
	}
	if !(SetupIntent{State: SetupSucceeded}).Succeeded() || (SetupIntent{Status: "succeeded"}).Succeeded() {
		t.Fatal("a setup's predicate reads the mapped state")
	}
	for _, s := range []RefundState{RefundSucceeded, RefundFailed, RefundCanceled} {
		if !s.Terminal() || !s.Valid() {
			t.Errorf("%q must be terminal and valid", s)
		}
	}
	if RefundPending.Terminal() || RefundState("").Terminal() || RefundState("SETTLED").Terminal() {
		t.Fatal("pending, empty and unmapped states are in flight")
	}
}

func TestIdempotencyPolicyParksOnAnUnknownWindow(t *testing.T) {
	if (IdempotencyPolicy{}).ReDriveAllowed(0) {
		t.Fatal("an unknown window never allows a re-drive")
	}
	p := IdempotencyPolicy{RetentionWindow: time.Hour}
	if !p.ReDriveAllowed(59*time.Minute) || p.ReDriveAllowed(time.Hour) {
		t.Fatal("a known window allows a re-drive strictly inside it")
	}
}

func TestReceiptModeAcceptsTheStripeAliasAndKeepsTheWire(t *testing.T) {
	for _, raw := range []string{"provider", "stripe", " STRIPE "} {
		m, ok := ParseReceiptMode(raw)
		if !ok || m != ReceiptModeProvider {
			t.Fatalf("ParseReceiptMode(%q) = %q, %v", raw, m, ok)
		}
	}
	if ReceiptModeProvider.WireValue() != "stripe" || ReceiptModeBoth.WireValue() != "both" ||
		ReceiptModeTokevo.WireValue() != "tokevo" {
		t.Fatal("the wire vocabulary changes only in the contract release")
	}
	if ReceiptModeProvider.PublishesTokevoReceiptFor(true) {
		t.Fatal("provider mode publishes no Tokevo receipt when the provider has one")
	}
	if !ReceiptModeProvider.PublishesTokevoReceiptFor(false) {
		t.Fatal("MP-14: with no provider receipt the Tokevo receipt is published regardless of mode")
	}
}

func TestDepositAnchorReadsTheRow(t *testing.T) {
	d := Deposit{Kind: DepositKindCheckout}
	if d.Anchor().Kind != AnchorNone || d.AnchoredOnPaymentIntent() {
		t.Fatal("a deposit with no provider object has no anchor")
	}
	d.ProviderPaymentID = "int_1"
	if a := d.Anchor(); a.Kind != AnchorPaymentIntent || a.ID != "int_1" || !d.AnchoredOnPaymentIntent() {
		t.Fatalf("a checkout-kind deposit with only an intent is intent-anchored, got %+v", a)
	}
	d.ProviderSessionID = "cs_1"
	if a := d.Anchor(); a.Kind != AnchorSession || a.ID != "cs_1" {
		t.Fatalf("the session is preferred when both are bound, got %+v", a)
	}
}

func TestProvenanceConflictComparesTheProviderFirst(t *testing.T) {
	d := Deposit{DepositID: "d1", Provider: ProviderStripe, ProviderPaymentID: "pi_1"}
	if err := d.ProvenanceConflict(ProviderPaymentFacts{Provider: ProviderStripe, PaymentIntentID: "pi_1"}); err != nil {
		t.Fatal(err)
	}
	if err := d.ProvenanceConflict(ProviderPaymentFacts{PaymentIntentID: "pi_1"}); err != nil {
		t.Fatal("an absent provider is tolerated like any absent field")
	}
	if err := d.ProvenanceConflict(ProviderPaymentFacts{Provider: ProviderAirwallex, PaymentIntentID: "pi_1"}); err == nil {
		t.Fatal("facts from another provider must be refused")
	}
}

func TestWebhookEnvelopeHeaderIsCaseInsensitive(t *testing.T) {
	env := WebhookEnvelope{Headers: map[string][]string{"X-Signature": {"abc"}}}
	if env.Header("x-signature") != "abc" || env.Header("X-SIGNATURE") != "abc" || env.Header("missing") != "" {
		t.Fatal("header lookup must be case-insensitive")
	}
	if (ProviderEvent{Provider: ProviderAirwallex, ID: "evt_1"}).Key() != "airwallex:evt_1" {
		t.Fatal("an event keys by its qualified id")
	}
	_ = context.Background()
}

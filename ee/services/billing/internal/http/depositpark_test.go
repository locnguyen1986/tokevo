package httpapi

import (
	"encoding/json"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
)

func TestAParkedDepositTellsTheCallerItNeedsAHuman(t *testing.T) {
	parkedAt := time.Date(2026, 2, 24, 9, 30, 0, 0, time.UTC)
	dep := billing.Deposit{
		DepositID:     "dep_parked",
		SubjectID:     "org_0000000000000001",
		PaymentStatus: billing.PaymentCheckoutCreated,
		ParkedAt:      &parkedAt,
		ParkReason: "the provider's idempotency retention lapsed before the crashed create " +
			"could be re-driven",
		CreatedAt: parkedAt.Add(-2 * time.Hour),
		UpdatedAt: parkedAt,
	}

	body := encodeDTO(t, depositToDTO(dep))
	if status, _ := body["status"].(string); status != "pending" {
		t.Fatalf("derived status = %q, want \"pending\": if a park has become a display "+
			"status, this test is testing the wrong thing", status)
	}
	needs, ok := body["needs_attention"]
	if !ok {
		t.Fatal("the caller-facing deposit carries no park indicator, so a payment that " +
			"needs a human is indistinguishable from one that is merely in flight")
	}
	if needs != true {
		t.Errorf("needs_attention = %v, want true", needs)
	}
	since, ok := body["needs_attention_since"].(string)
	if !ok {
		t.Fatal("needs_attention_since is missing; a customer told to contact support " +
			"cannot say since when")
	}
	if got, err := time.Parse(time.RFC3339Nano, since); err != nil {
		t.Errorf("needs_attention_since = %q, which is not a timestamp: %v", since, err)
	} else if !got.Equal(parkedAt) {
		t.Errorf("needs_attention_since = %s, want the park time %s", got, parkedAt)
	}

	if _, leaked := body["park_reason"]; leaked {
		t.Error("the machine's park reason leaked onto the caller-facing view")
	}
}

func TestAnUnparkedDepositSaysSoExplicitly(t *testing.T) {
	body := encodeDTO(t, depositToDTO(billing.Deposit{
		DepositID:     "dep_healthy",
		PaymentStatus: billing.PaymentCheckoutCreated,
	}))
	needs, ok := body["needs_attention"]
	if !ok {
		t.Fatal("needs_attention is absent on a healthy deposit; false has to be on the wire")
	}
	if needs != false {
		t.Errorf("needs_attention = %v, want false", needs)
	}
	if _, present := body["needs_attention_since"]; present {
		t.Error("needs_attention_since is present on a deposit that was never parked")
	}
}

func TestTheOperatorViewStillCarriesTheParkReason(t *testing.T) {
	parkedAt := time.Date(2026, 2, 24, 9, 30, 0, 0, time.UTC)
	body := encodeDTO(t, opsDepositToDTO(billing.Deposit{
		DepositID:     "dep_parked",
		PaymentStatus: billing.PaymentCheckoutCreated,
		ParkedAt:      &parkedAt,
		ParkReason:    "no session recorded and the idempotency key has expired",
		CreatedAt:     parkedAt.Add(-time.Hour),
	}, parkedAt.Add(time.Hour)))
	if body["needs_attention"] != true {
		t.Error("the ops view lost the park indicator it embeds")
	}
	if body["park_reason"] == nil {
		t.Error("the ops view lost the park reason")
	}
	if body["parked_at"] == nil {
		t.Error("the ops view lost parked_at")
	}
}

func encodeDTO(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal the deposit view: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode the deposit view: %v", err)
	}
	return out
}

func TestAClosedParkedDepositNeedsNobody(t *testing.T) {
	parkedAt := time.Date(2026, 2, 24, 9, 30, 0, 0, time.UTC)
	closedAt := parkedAt.Add(48 * time.Hour)
	dep := billing.Deposit{
		DepositID:         "dep_parked_then_closed",
		SubjectID:         "org_0000000000000001",
		PaymentStatus:     billing.PaymentCheckoutCreated,
		ParkedAt:          &parkedAt,
		ParkReason:        "the provider's idempotency retention lapsed",
		ManuallyClosedAt:  &closedAt,
		ManualCloseReason: "confirmed with the customer: the card was never charged",
		CreatedAt:         parkedAt.Add(-2 * time.Hour),
		UpdatedAt:         closedAt,
	}

	body := encodeDTO(t, depositToDTO(dep))
	if needs := body["needs_attention"]; needs != false {
		t.Errorf("needs_attention = %v, want false: an operator has already ruled on this "+
			"purchase, and a queue that still counts what somebody has dealt with only "+
			"ever grows", needs)
	}
	if since, ok := body["needs_attention_since"].(string); !ok || since == "" {
		t.Errorf("needs_attention_since = %v, want the park timestamp retained: withholding "+
			"the flag must not erase when the machine gave up", body["needs_attention_since"])
	}
	if reason, _ := body["manual_close_reason"].(string); reason == "" {
		t.Error("the manual close reason vanished from the caller's answer")
	}
}

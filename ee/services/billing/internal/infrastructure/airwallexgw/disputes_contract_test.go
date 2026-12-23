package airwallexgw

import (
	"context"
	"net/http"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
)

func TestRefundSucceededWireStatus(t *testing.T) {
	if got := RefundStatusToState("SUCCEEDED"); got != billing.RefundSucceeded {
		t.Fatalf("documented terminal refund status mapped to %q", got)
	}
}

// Fixtures follow the provider's documented wire contract, independently of
// fakeairwallex: reason is an object; page_after is returned and sent as page.
// https://www.airwallex.com/docs/api/2022-09-09/payments/payment_disputes
func TestDisputeReasonObject(t *testing.T) {
	f := newFakeAWX(t)
	f.handlers["GET /api/v1/pa/payment_disputes/dst_1"] = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"dst_1","stage":"CHARGEBACK","status":"REQUIRES_RESPONSE","amount":10,"currency":"USD","reason":{"type":"FRAUDULENT","description":"Fraudulent transaction","original_code":"4837"}}`))
	}
	g := testGateway(t, f, nil)
	facts, err := g.ReadDispute(context.Background(), "dst_1")
	if err != nil {
		t.Fatal(err)
	}
	if facts.Reason != "FRAUDULENT" || facts.AmountMinor != 1000 {
		t.Fatalf("unexpected facts: %+v", facts)
	}
}

func TestDisputeCursorContract(t *testing.T) {
	for _, discovery := range []bool{false, true} {
		name := "payment"
		if discovery {
			name = "discovery"
		}
		t.Run(name, func(t *testing.T) {
			f := newFakeAWX(t)
			calls := 0
			f.handlers["GET /api/v1/pa/payment_disputes"] = func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Query().Has("page_after") {
					t.Error("response cursor must be sent as page")
				}
				switch r.URL.Query().Get("page") {
				case "":
					_, _ = w.Write([]byte(`{"items":[],"page_after":"next+/="}`))
				case "next+/=":
					_, _ = w.Write([]byte(`{"items":[{"id":"dst_2","stage":"RFI","status":"REQUIRES_RESPONSE","amount":10,"currency":"USD"}],"page_after":null}`))
				default:
					t.Errorf("unexpected cursor %q", r.URL.RawQuery)
				}
			}
			g := testGateway(t, f, nil)
			if discovery {
				got, err := g.DiscoverDisputes(context.Background(), time.Now().Add(-time.Hour), time.Now())
				if err != nil || !got.Complete || len(got.Disputes) != 1 {
					t.Fatalf("result=%+v err=%v", got, err)
				}
			} else {
				got, err := g.listDisputesForIntent(context.Background(), "int_1", "")
				if err != nil || !got.Complete || len(got.Disputes) != 1 {
					t.Fatalf("result=%+v err=%v", got, err)
				}
			}
			if calls != 2 {
				t.Fatalf("requests=%d; want both pages", calls)
			}
		})
	}
}

func TestRepeatedDisputeCursorRefusesCompleteness(t *testing.T) {
	f := newFakeAWX(t)
	f.handlers["GET /api/v1/pa/payment_disputes"] = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[],"page_after":"stuck"}`))
	}
	g := testGateway(t, f, nil)
	got, err := g.listDisputesForIntent(context.Background(), "int_1", "")
	if err == nil || got.Complete {
		t.Fatalf("result=%+v err=%v", got, err)
	}
	discovered, err := g.DiscoverDisputes(context.Background(), time.Now().Add(-time.Hour), time.Now())
	if err == nil || discovered.Complete {
		t.Fatalf("result=%+v err=%v", discovered, err)
	}
}

func TestDiscoveryReportsAnUnreadableItemBesideTheOthers(t *testing.T) {
	f := newFakeAWX(t)
	f.handlers["GET /api/v1/pa/payment_disputes"] = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[
			{"id":"dst_bad","stage":"RFI","status":"REQUIRES_RESPONSE","amount":10,"currency":"XXX"},
			{"id":"dst_good","stage":"RFI","status":"REQUIRES_RESPONSE","amount":10,"currency":"USD"}]}`))
	}
	got, err := testGateway(t, f, nil).DiscoverDisputes(context.Background(), time.Now().Add(-time.Hour), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Complete || len(got.Disputes) != 1 || got.Disputes[0].Facts.DisputeID != "dst_good" ||
		len(got.Failures) != 1 || got.Failures[0].DisputeID != "dst_bad" {
		t.Fatalf("discovery = %+v, want the good item and the bad one named", got)
	}
}

// Its own deadline leaves an unfinished window for the caller to halve; a caller
// that went away is an error.
func TestDiscoveryOutOfTimeIsAnUnfinishedWindow(t *testing.T) {
	for _, callerGone := range []bool{false, true} {
		f := newFakeAWX(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f.handlers["GET /api/v1/pa/payment_disputes"] = func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") != "" {
				if callerGone {
					cancel()
				}
				<-r.Context().Done()
				return
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"dst_1","stage":"RFI","status":"REQUIRES_RESPONSE","amount":10,"currency":"USD"}],"page_after":"p2"}`))
		}
		g := testGateway(t, f, nil)
		g.discoveryTimeout = 500 * time.Millisecond
		got, err := g.DiscoverDisputes(ctx, time.Now().Add(-time.Hour), time.Now())
		if callerGone != (err != nil) || got.Complete || len(got.Disputes) != 1 {
			t.Fatalf("caller gone %v: discovery = %+v, err = %v", callerGone, got, err)
		}
	}
}

func TestAmbiguousStatusesAreRetryable(t *testing.T) {
	for status, retryable := range map[int]bool{400: false, 404: false, 408: true, 409: true, 422: false, 429: true, 500: true} {
		pe := billing.AsProtocolError(providerError("op", status, nil, nil))
		if pe.Retryable != retryable || pe.Terminal == retryable {
			t.Errorf("HTTP %d: retryable = %v, terminal = %v", status, pe.Retryable, pe.Terminal)
		}
	}
}

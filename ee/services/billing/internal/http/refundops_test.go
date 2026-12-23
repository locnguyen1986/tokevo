package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

type stubRefunder struct {
	out deposits.RefundOutcome
	err error
}

func (s stubRefunder) RefundDeposit(context.Context, deposits.RefundDepositRequest) (deposits.RefundOutcome, error) {
	return s.out, s.err
}

const verifiedOpsPrincipal = "tokevo-billing-ops:0a1b2c3d"

func withOpsPrincipal(c *gin.Context) {
	c.Set(servicePrincipalKey, verifiedOpsPrincipal)
	c.Next()
}

func opsRefundRouter(ops *OpsAPI) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/deposits/:depositId/refund", withOpsPrincipal, ops.PostDepositRefund)
	return router
}

func postRefund(t *testing.T, ops *OpsAPI, body string) map[string]any {
	t.Helper()
	router := opsRefundRouter(ops)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/deposits/dep-1/refund", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	return out
}

func TestRefundVerbReportsSettlementFromStateAndFromThisCall(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name                string
		out                 deposits.RefundOutcome
		settled, byThisCall bool
	}{
		{
			name: "this call settled it",
			out: deposits.RefundOutcome{
				Order:   billing.RefundOrder{RefundOrderID: "o1", State: billing.RefundOrderSucceeded},
				Created: true, Settled: true,
			},
			settled: true, byThisCall: true,
		},
		{
			name: "a replay over an order that already settled",
			out: deposits.RefundOutcome{
				Order:   billing.RefundOrder{RefundOrderID: "o1", State: billing.RefundOrderSucceeded},
				Created: false, Settled: false,
			},
			settled: true, byThisCall: false,
		},
		{
			name: "still with the provider",
			out: deposits.RefundOutcome{
				Order: billing.RefundOrder{
					RefundOrderID: "o1", State: billing.RefundOrderProviderRequested,
				},
				Created: true, Settled: false,
			},
			settled: false, byThisCall: false,
		},
		{
			name: "the provider refused it",
			out: deposits.RefundOutcome{
				Order:   billing.RefundOrder{RefundOrderID: "o1", State: billing.RefundOrderFailed},
				Created: true, Settled: false,
			},
			settled: false, byThisCall: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ops := &OpsAPI{
				Refunder: stubRefunder{out: tc.out},
				Now:      func() time.Time { return now },
			}
			got := postRefund(t, ops, `{"actor":"oncall","reason":"gate test"}`)
			if got["settled"] != tc.settled {
				t.Errorf("settled = %v, want %v", got["settled"], tc.settled)
			}
			if got["settled_by_this_call"] != tc.byThisCall {
				t.Errorf("settled_by_this_call = %v, want %v",
					got["settled_by_this_call"], tc.byThisCall)
			}
		})
	}
}

func TestRefundVerbRequiresAReason(t *testing.T) {
	for _, body := range []string{
		`{}`,
		`{"actor":"oncall"}`,
		`{"on_behalf_of":"a customer"}`,
		`{"reason":"   "}`,
	} {
		ops := &OpsAPI{Refunder: stubRefunder{}, Now: time.Now}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/deposits/dep-1/refund", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		opsRefundRouter(ops).ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			t.Errorf("body %s must be refused, got 200", body)
		}
	}
}

func TestRefundVerbAuditsTheVerifiedPrincipalNotTheBody(t *testing.T) {
	recorder := &recordingRefunder{}
	ops := &OpsAPI{Refunder: recorder, Now: time.Now}

	got := postRefund(t, ops,
		`{"actor":"someone-else","on_behalf_of":"ticket-4471","reason":"duplicate charge"}`)

	if recorder.got.Actor != verifiedOpsPrincipal {
		t.Errorf("audited actor = %q, want the verified principal %q — the audit column "+
			"holds caller-chosen text", recorder.got.Actor, verifiedOpsPrincipal)
	}
	if recorder.got.Actor == "someone-else" {
		t.Error("the body chose the audited actor")
	}
	if recorder.got.Reason != "duplicate charge" {
		t.Errorf("reason = %q; the REASON is the caller's to supply and must survive",
			recorder.got.Reason)
	}
	if got["actor"] != verifiedOpsPrincipal {
		t.Errorf("response actor = %v, want %q", got["actor"], verifiedOpsPrincipal)
	}
	if got["on_behalf_of"] != "ticket-4471" {
		t.Errorf("response on_behalf_of = %v, want the descriptive name to survive",
			got["on_behalf_of"])
	}
}

func TestRefundVerbFoldsTheLegacyActorFieldIntoOnBehalfOf(t *testing.T) {
	recorder := &recordingRefunder{}
	ops := &OpsAPI{Refunder: recorder, Now: time.Now}

	got := postRefund(t, ops, `{"actor":"oncall","reason":"duplicate charge"}`)

	if got["on_behalf_of"] != "oncall" {
		t.Errorf("on_behalf_of = %v, want the legacy actor field folded in", got["on_behalf_of"])
	}
	if recorder.got.Actor != verifiedOpsPrincipal {
		t.Errorf("audited actor = %q, want %q", recorder.got.Actor, verifiedOpsPrincipal)
	}
}

func TestRefundVerbFailsClosedWithNoVerifiedPrincipal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := &recordingRefunder{}
	router := gin.New()
	router.POST("/deposits/:depositId/refund",
		(&OpsAPI{Refunder: recorder, Now: time.Now}).PostDepositRefund)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/deposits/dep-1/refund",
		strings.NewReader(`{"actor":"oncall","reason":"duplicate charge"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	if rec.Code == http.StatusOK {
		t.Fatalf("a refund with no verified principal must be refused, got 200: %s",
			rec.Body.String())
	}
	if recorder.calls != 0 {
		t.Error("an unattributable refund reached the saga")
	}
}

type recordingRefunder struct {
	got   deposits.RefundDepositRequest
	calls int
}

func (r *recordingRefunder) RefundDeposit(_ context.Context,
	req deposits.RefundDepositRequest) (deposits.RefundOutcome, error) {
	r.calls++
	r.got = req
	return deposits.RefundOutcome{
		Order:   billing.RefundOrder{RefundOrderID: "o1", State: billing.RefundOrderSucceeded},
		Created: true, Settled: true,
	}, nil
}

func TestRefundVerbPersistsOnBehalfOf(t *testing.T) {
	recorder := &recordingRefunder{}
	ops := &OpsAPI{Refunder: recorder, Now: time.Now}

	postRefund(t, ops, `{"on_behalf_of":"ticket-4471","reason":"duplicate charge"}`)

	if recorder.got.OnBehalfOf != "ticket-4471" {
		t.Errorf("RefundDepositRequest.OnBehalfOf = %q, want %q", recorder.got.OnBehalfOf, "ticket-4471")
	}
	if recorder.got.Actor != verifiedOpsPrincipal {
		t.Errorf("RefundDepositRequest.Actor = %q, want the verified principal", recorder.got.Actor)
	}
	recorder = &recordingRefunder{}
	ops = &OpsAPI{Refunder: recorder, Now: time.Now}
	postRefund(t, ops, `{"actor":"oncall","reason":"duplicate charge"}`)
	if recorder.got.OnBehalfOf != "oncall" {
		t.Errorf("legacy actor folded into OnBehalfOf = %q, want %q", recorder.got.OnBehalfOf, "oncall")
	}
}

func TestRefundVerbRefusesAnOverlongOnBehalfOf(t *testing.T) {
	tooLong := strings.Repeat("x", maxOnBehalfOfLen+1)
	for _, body := range []string{
		`{"on_behalf_of":"` + tooLong + `","reason":"customer asked"}`,
		`{"actor":"` + tooLong + `","reason":"customer asked"}`,
	} {
		ops := &OpsAPI{Refunder: stubRefunder{}, Now: time.Now}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/deposits/dep-1/refund", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		opsRefundRouter(ops).ServeHTTP(rec, req)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("an overlong on_behalf_of must be the surface's invalid_request refusal, got %d: %s", rec.Code, rec.Body.String())
		}
	}
}

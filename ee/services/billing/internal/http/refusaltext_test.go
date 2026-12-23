package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

// The projection prints this service's amounts a million times too large, so
// its text must not reach a response.
func TestRefusalsCarryNoProjectionAmounts(t *testing.T) {
	const problem = "AZ-28: customer_charge 1500000.000000 exceeds the authorized 1000000.000000"
	store := &fakeStore{
		result: billing.OperationResult{
			ChargeEventID: "ce-1", State: billingcontract.AuthorizationActive,
			Code: billingcontract.CodeCaptureExceedsAuthorized, HTTPStatus: 409,
			Alert: billingcontract.AlertPage, Problem: problem,
		},
	}
	store.evidence.Outcome.Code = billingcontract.CodeEvidenceInvalid
	store.evidence.Outcome.HTTPStatus = 422
	store.evidence.Outcome.Problem = "loss_amount must equal 1500000.000000"
	e := newEnv(t, store)
	for path, body := range map[string]string{
		"/internal/v1/authorizations": `{"charge_event_id":"ce-1","billing_subject_id":"org_0000000000000001",
			"max_amount":"1.5","currency":"USD","pricing_version":"pv-1","operation_epoch":"2026-08-23T12:00:00Z"}`,
		"/internal/v1/charges/ce-1/late-evidence": `{"evidence_id":"ev-1","execution_id":"ex-1",
			"revised_rated":"1","loss_kind":"MISPRICING","loss_amount":"0"}`,
	} {
		rr := e.call(t, http.MethodPost, path, testServiceToken, body)
		if rr.Code != 409 && rr.Code != 422 || !strings.Contains(rr.Body.String(), refusedMessage) {
			t.Errorf("%s = %d %s, want the fixed refusal text", path, rr.Code, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), "000000.000000") {
			t.Errorf("%s leaks a mis-scaled amount: %s", path, rr.Body.String())
		}
	}
}

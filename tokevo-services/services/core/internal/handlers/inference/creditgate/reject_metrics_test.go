package creditgate

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/inferencemetrics"
)

func TestAdmissionRefusalsAreCountedAtTheCreditStage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		err  error
		code string
	}{
		{&RefusalError{Refusal: &billingadmission.Refusal{HTTPStatus: 402, Code: billingadmission.CodeInsufficientCredit}}, "insufficient_credit"},
		{&RefusalError{Refusal: principalProvisioning("pending")}, "principal_provisioning"},
		{&RefusalError{Refusal: &billingadmission.Refusal{HTTPStatus: 503, Code: billingadmission.CodeBillingUnavailable, RetryAfter: true}}, "billing_unavailable"},
		{&usagelimits.LimitExceededError{Result: &usagelimits.CheckResult{RetryAfterSeconds: 60}}, inferencemetrics.CodeUsageLimitExceeded},
	} {
		before := inferencemetrics.RejectCount(inferencemetrics.StageCredit, tc.code)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		if !WriteAdmissionRefusal(c, tc.err) {
			t.Fatalf("%s: not rendered", tc.code)
		}
		if got := inferencemetrics.RejectCount(inferencemetrics.StageCredit, tc.code); got != before+1 {
			t.Fatalf("credit/%s delta = %v, want 1", tc.code, got-before)
		}
	}
}

func TestANonRefusalIsNotCounted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	before := inferencemetrics.RejectCount(inferencemetrics.StageCredit, inferencemetrics.Other)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	if WriteAdmissionRefusal(c, errors.New("boom")) {
		t.Fatal("a plain error was rendered as a refusal")
	}
	if inferencemetrics.RejectCount(inferencemetrics.StageCredit, inferencemetrics.Other) != before {
		t.Fatal("a plain error was counted as a credit refusal")
	}
}

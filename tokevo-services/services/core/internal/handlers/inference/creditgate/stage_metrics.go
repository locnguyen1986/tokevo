package creditgate

import (
	"errors"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	middlewares "tokevo/core/internal/middleware"
)

func observeLimitReserve(c *gin.Context, start time.Time, err error) {
	if !middlewares.AdmissionTimed(c) {
		return
	}
	outcome := inferencemetrics.OutcomeOK
	if err != nil {
		outcome = inferencemetrics.OutcomeError
		var breach *usagelimits.LimitExceededError
		if errors.As(err, &breach) {
			outcome = inferencemetrics.OutcomeRejected
		}
	}
	inferencemetrics.ObserveAdmissionSince(inferencemetrics.AdmissionUsageLimitReserve, outcome, start)
}

func observeCreditAuthorize(c *gin.Context, start time.Time, dec billingadmission.Decision, err error) {
	if !middlewares.AdmissionTimed(c) {
		return
	}
	outcome := inferencemetrics.OutcomeOK
	switch {
	case err != nil:
		outcome = inferencemetrics.OutcomeError
	case dec.LimitExceeded() || !dec.Proceed:
		outcome = inferencemetrics.OutcomeRejected
	}
	inferencemetrics.ObserveAdmissionSince(inferencemetrics.AdmissionCreditAuthorize, outcome, start)
}

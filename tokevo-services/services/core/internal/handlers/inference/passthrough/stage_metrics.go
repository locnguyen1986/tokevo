package passthrough

import (
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	middlewares "tokevo/core/internal/middleware"
)

func ModelResolutionOutcome(err error, platformRoutable bool) inferencemetrics.Outcome {
	switch {
	case err == nil && platformRoutable:
		return inferencemetrics.OutcomeOK
	case err == nil || platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound):
		return inferencemetrics.OutcomeRejected
	default:
		return inferencemetrics.OutcomeError
	}
}

func ObserveModelResolution(c *gin.Context, start time.Time, outcome inferencemetrics.Outcome) {
	middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionModelResolution, outcome, start)
}

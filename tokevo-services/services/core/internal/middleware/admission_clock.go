package middlewares

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/routing/inferencemetrics"
)

const admissionClockKey = "tokevo.inference.admission_clock"

type admissionClock struct {
	start          time.Time
	identityMarked bool
	dispatched     bool
	route          inferencemetrics.RouteKind
}

func isInferenceGeneration(method, fullPath string) bool {
	if method != http.MethodPost {
		return false
	}
	switch fullPath {
	case "/v1/chat/completions", "/v1/messages", "/v1/responses", "/v1/images/generations", "/v1/images/edits", "/v1/systemone":
		return true
	}
	return false
}

func InferenceAdmissionClock() gin.HandlerFunc {
	return func(c *gin.Context) {
		if isInferenceGeneration(c.Request.Method, c.FullPath()) {
			c.Set(admissionClockKey, &admissionClock{start: time.Now()})
		}
		c.Next()
	}
}

func clockOf(c *gin.Context) *admissionClock {
	if c == nil {
		return nil
	}
	v, ok := c.Get(admissionClockKey)
	if !ok {
		return nil
	}
	clock, _ := v.(*admissionClock)
	return clock
}

func AdmissionTimed(c *gin.Context) bool { return clockOf(c) != nil }

func ObserveAdmissionStage(c *gin.Context, stage inferencemetrics.AdmissionStage, outcome inferencemetrics.Outcome, start time.Time) {
	clock := clockOf(c)
	if clock == nil {
		return
	}
	inferencemetrics.ObserveAdmissionRouteSince(stage, clock.route, outcome, start)
}

func MarkAdmissionAutoRoute(c *gin.Context) {
	if clock := clockOf(c); clock != nil {
		clock.route = inferencemetrics.RouteAuto
	}
}

func AdmissionIdentityMark() gin.HandlerFunc {
	return func(c *gin.Context) {
		if clock := clockOf(c); clock != nil && !clock.identityMarked {
			clock.identityMarked = true
			inferencemetrics.ObserveAdmissionSince(inferencemetrics.AdmissionIdentity, inferencemetrics.OutcomeOK, clock.start)
		}
		c.Next()
	}
}

func ObserveAdmissionDispatch(c *gin.Context) {
	clock := clockOf(c)
	if clock == nil || clock.dispatched {
		return
	}
	clock.dispatched = true
	inferencemetrics.ObserveAdmissionRouteSince(inferencemetrics.AdmissionTotal, clock.route, inferencemetrics.OutcomeOK, clock.start)
}

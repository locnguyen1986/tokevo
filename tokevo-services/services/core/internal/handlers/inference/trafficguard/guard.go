package trafficguard

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"tokevo/contract"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/handlers/inference/refusaldialect"
	middlewares "tokevo/core/internal/middleware"
)

const unknownModelKey = "tokevo.trafficguard.unknown_model"

var ErrUnknownModelForward = errors.New("request exempted from traffic-guard as an unknown model reached a forward")

func ExemptUnknownModel(c *gin.Context) { c.Set(unknownModelKey, true) }

func ExemptedAsUnknownModel(c *gin.Context) bool { return c != nil && c.GetBool(unknownModelKey) }

func IsGeneration(method, path string) bool {
	if method == http.MethodGet {
		return path == "/v1/realtime"
	}
	if method != http.MethodPost {
		return false
	}
	switch path {
	case "/v1/chat/completions", "/v1/messages", "/v1/responses", "/v1/images/generations", "/v1/images/edits", "/v1/systemone",
		"/v1/audio/transcriptions", "/v1/audio/speech", "/v1/realtime/calls", "/v1/web_search", "/v1/web_fetch":
		return true
	}
	return false
}

func Middleware(service *trafficlimit.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if service == nil || !IsGeneration(c.Request.Method, c.FullPath()) {
			c.Next()
			return
		}
		ar, ok := contract.AuthorizedRequestFromContext(c)
		if !ok {
			inferencemetrics.ObserveReject(inferencemetrics.StageGuard, inferencemetrics.CodeAuthenticationRequired)
			c.AbortWithStatusJSON(401, gin.H{"error": "authentication_required"})
			return
		}
		if ExemptedAsUnknownModel(c) {
			c.Next()
			return
		}
		p := ar.Principal
		org := fmt.Sprint(p.OrgID)
		buckets := []trafficlimit.Bucket{service.Bucket("organization", org), service.Bucket("user", org+":"+fmt.Sprint(p.ID))}
		if p.TeamID > 0 {
			buckets = append(buckets, service.Bucket("team", org+":"+fmt.Sprint(p.TeamID)))
		}
		if p.APIKeyID != "" {
			buckets = append(buckets, service.Bucket("key", p.APIKeyID))
		}
		tokens := int64(-1)
		counts, mustBound := false, false
		for _, b := range buckets {
			counts = counts || b.CountsTokens()
			mustBound = mustBound || b.EnforcesTokenBound()
		}
		if counts && (trafficlimit.IsVoicePath(c.FullPath()) || trafficlimit.IsWebToolPath(c.FullPath())) {
			tokens = planReservation(c, c.FullPath(), nil).For(nil)
		} else if counts {
			contentType := c.ContentType()
			readable := contentType == "application/json" ||
				(trafficlimit.IsImagesPath(c.FullPath()) && contentType == "multipart/form-data")
			if !readable {
				if mustBound {
					rejectAtGuard(c, trafficlimit.ErrUnbounded)
					return
				}
			} else {
				raw, err := guardBody(c)
				if err != nil || len(raw) > 32*1024*1024 {
					inferencemetrics.ObserveReject(inferencemetrics.StageGuard, inferencemetrics.CodeRequestTooLarge)
					c.AbortWithStatusJSON(413, gin.H{"error": "request_too_large"})
					return
				}
				tokens = planReservation(c, c.FullPath(), raw).For(raw)
			}
		}

		acquireStart := time.Now()
		lease, err := service.Acquire(c.Request.Context(), buckets, tokens)
		middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionTrafficAcquire, CapacityOutcome(err), acquireStart)
		if err != nil {
			rejectAtGuard(c, err)
			return
		}
		defer lease.Release()
		ctx, cancel := lease.KeepAlive(c.Request.Context())
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func guardBody(c *gin.Context) ([]byte, error) {
	if raw, ok := middlewares.RawBody(c); ok {
		return raw, nil
	}
	if middlewares.RawBodyTooLarge(c) {
		return nil, errors.New("request body too large")
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 32*1024*1024+1))
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	return raw, err
}

const reservationKey = "tokevo.trafficguard.reservation_plan"

type reservationMemo struct {
	raw       []byte
	estimator string
	plan      trafficlimit.ReservationPlan
}

func sameBytes(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

func planReservation(c *gin.Context, path string, raw []byte) trafficlimit.ReservationPlan {
	var plan trafficlimit.ReservationPlan
	if boundary := multipartBoundary(c, path); boundary != "" {
		plan = trafficlimit.PlanImagesReservation(raw, boundary)
	} else {
		plan = trafficlimit.PlanReservation(path, raw)
	}
	if c != nil {
		c.Set(reservationKey, &reservationMemo{raw: raw, estimator: trafficlimit.Estimator(path), plan: plan})
	}
	return plan
}

func ReservationFor(c *gin.Context, path string, raw, body []byte) int64 {
	if c != nil {
		if v, ok := c.Get(reservationKey); ok {
			if m, ok := v.(*reservationMemo); ok && sameBytes(m.raw, raw) && m.estimator == trafficlimit.Estimator(path) {
				return m.plan.For(body)
			}
		}
	}
	if boundary := multipartBoundary(c, path); boundary != "" {
		return trafficlimit.PlanImagesReservation(body, boundary).For(body)
	}
	return trafficlimit.TokenReservationForDialect(path, body)
}

func multipartBoundary(c *gin.Context, path string) string {
	if c == nil || c.Request == nil || !trafficlimit.IsImagesPath(path) {
		return ""
	}
	mediaType, params, err := mime.ParseMediaType(c.Request.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		return ""
	}
	return params["boundary"]
}

func CapacityOutcome(err error) inferencemetrics.Outcome {
	if err == nil {
		return inferencemetrics.OutcomeOK
	}
	var refusal *trafficlimit.Refusal
	if errors.As(err, &refusal) || errors.Is(err, trafficlimit.ErrUnbounded) {
		return inferencemetrics.OutcomeRejected
	}
	return inferencemetrics.OutcomeError
}

func rejectAtGuard(c *gin.Context, err error) {
	inferencemetrics.ObserveReject(inferencemetrics.StageGuard, trafficlimit.RefusalCode(err))
	WriteError(c, err)
}

func WriteError(c *gin.Context, err error) {
	status, code, retry := 503, trafficlimit.RefusalCode(err), 2
	var refusal *trafficlimit.Refusal
	if errors.As(err, &refusal) {
		status = 429
		retry = refusal.RetryAfter
	}
	if errors.Is(err, trafficlimit.ErrUnbounded) {
		status = 422
		retry = 0
	}
	if retry > 0 {
		c.Header("Retry-After", strconv.Itoa(retry))
	}
	dialect := refusaldialect.Of(c)
	message := code
	if dialect != refusaldialect.Flat {
		message = Message(code, retry)
	}
	c.AbortWithStatusJSON(status, refusaldialect.Envelope(dialect, status, code, message,
		gin.H{"retryable": retry > 0, "retry_after_seconds": retry}))
}

func Message(code string, retryAfter int) string {
	wait := ""
	if retryAfter > 0 {
		wait = fmt.Sprintf(" Retry after %d seconds.", retryAfter)
	}
	switch code {
	case "rate_limit":
		return "Tokevo rate limit reached for this organization, team, user or API key." + wait
	case "concurrency_limit":
		return "Too many concurrent requests for this organization, team, user or API key." + wait
	case "upstream_cooldown":
		return "The upstream provider for this request is cooling down after it rate-limited Tokevo." + wait
	case "traffic_capacity_unavailable":
		return "Tokevo could not check traffic capacity for this request." + wait
	case "traffic_token_bound_required":
		return "This organization's traffic policy needs an output token bound: send a JSON body " +
			"with max_tokens (or max_output_tokens) set."
	default:
		return "Request refused by the Tokevo traffic policy (" + code + ")." + wait
	}
}

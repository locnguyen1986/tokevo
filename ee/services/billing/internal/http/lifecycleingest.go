package httpapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
)

type lifecycleIngestRequest struct {
	EventID          string          `json:"event_id"`
	Kind             string          `json:"kind"`
	BillingSubjectID string          `json:"billing_subject_id"`
	SubjectVersion   uint64          `json:"subject_version"`
	OccurredAt       string          `json:"occurred_at"`
	Payload          json.RawMessage `json:"payload"`
}

type LifecycleIngest interface {
	HandleEvent(ctx context.Context, ev billing.LifecycleEvent) (billing.LifecycleDecision, error)
}

func (a *API) PostSubjectLifecycle(c *gin.Context) {
	if a.Lifecycle == nil {
		writeError(c, billing.ErrInternal("no lifecycle handler is wired into the internal API", nil))
		return
	}
	var req lifecycleIngestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	kind := billing.LifecycleEventKind(strings.TrimSpace(req.Kind))
	if _, _, known := billing.TargetStateFor(kind); !known {
		writeError(c, billing.ErrInvalidRequest(
			"unknown lifecycle event kind "+req.Kind+"; BS-16's set is closed, and a fact "+
				"this build cannot apply must not be acknowledged"))
		return
	}
	if strings.TrimSpace(req.EventID) == "" {
		writeError(c, billing.ErrInvalidRequest(
			"event_id is required: it is the third component of BS-16's idempotency key"))
		return
	}
	if req.SubjectVersion > math.MaxInt64 {
		writeError(c, billing.ErrInvalidRequest(
			"subject_version exceeds int64; the column is bigint and a wrapped negative "+
				"version would order before every fact already applied"))
		return
	}

	ev := billing.LifecycleEvent{
		Kind:           kind,
		SubjectID:      strings.TrimSpace(req.BillingSubjectID),
		EventID:        strings.TrimSpace(req.EventID),
		SubjectVersion: int64(req.SubjectVersion),
		Now:            a.now(),
	}
	if ts := strings.TrimSpace(req.OccurredAt); ts != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			ev.OccurredAt = parsed.UTC()
		}
	}
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = ev.Now
	}
	applyLifecyclePayload(&ev, req.Payload)

	decision, err := a.Lifecycle.HandleEvent(c.Request.Context(), ev)
	if err != nil {
		log.Error().Err(err).
			Str("kind", string(ev.Kind)).
			Str("billing_subject_id", ev.SubjectID).
			Str("event_id", ev.EventID).
			Msg("could not apply an org lifecycle fact; core's dispatcher will retry it")
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": gin.H{
				"code":    "lifecycle_unavailable",
				"message": "the lifecycle fact could not be applied; retry",
			},
		})
		return
	}

	body := gin.H{
		"outcome":            string(decision.Outcome),
		"billing_subject_id": ev.SubjectID,
		"event_id":           ev.EventID,
	}
	if decision.Reason != "" {
		body["reason"] = decision.Reason
	}
	if decision.Outcome == billing.LifecycleRefused {
		log.Warn().
			Str("kind", string(ev.Kind)).
			Str("billing_subject_id", ev.SubjectID).
			Str("event_id", ev.EventID).
			Str("reason", decision.Reason).
			Msg("an org lifecycle fact was REFUSED; it will stay in core's backlog until an operator acts")
		c.JSON(http.StatusUnprocessableEntity, body)
		return
	}
	c.JSON(http.StatusOK, body)
}

func applyLifecyclePayload(ev *billing.LifecycleEvent, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return
	}
	ev.Payload = fields
	str := func(key string) string {
		v, _ := fields[key].(string)
		return strings.TrimSpace(v)
	}
	ev.DisplayName = str("name")
	ev.DisplaySlug = str("slug")
	ev.Actor = firstNonEmptyString(str("actor"), str("created_by"))
	ev.IntoSubjectID = str("into_billing_subject_id")
	if v, ok := fields["is_personal"].(bool); ok {
		ev.IsPersonal = v
	}
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

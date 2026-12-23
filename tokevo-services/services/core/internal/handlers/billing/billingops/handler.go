package billingops

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingsettle"
)

type Handler struct {
	ops    *billingsettle.Ops
	outbox billingcharge.Repository
	log    zerolog.Logger
}

func NewHandler(ops *billingsettle.Ops, outbox billingcharge.Repository, log zerolog.Logger) *Handler {
	return &Handler{
		ops: ops, outbox: outbox,
		log: log.With().Str("component", "billing-settlement-ops").Logger(),
	}
}

type envelopeDTO struct {
	ExecutionID      string `json:"execution_id"`
	ChargeEventID    string `json:"charge_event_id"`
	BillingSubjectID string `json:"billing_subject_id"`
	Resolution       string `json:"resolution"`
	FenceToken       int64  `json:"fence_token"`

	Attempts      int    `json:"attempts"`
	NextAttemptAt string `json:"next_attempt_at"`
	LastError     string `json:"last_error"`

	DispatchedAt     string `json:"dispatched_at,omitempty"`
	DeadLetteredAt   string `json:"dead_lettered_at,omitempty"`
	DeadLetterReason string `json:"dead_letter_reason,omitempty"`

	ClaimedBy  string `json:"claimed_by,omitempty"`
	ClaimUntil string `json:"claim_until,omitempty"`
	CreatedAt  string `json:"created_at"`
}

const rfc3339 = "2006-01-02T15:04:05.999999999Z07:00"

func toDTO(row billingcharge.Row) envelopeDTO {
	out := envelopeDTO{
		ExecutionID:      row.ExecutionID.String(),
		ChargeEventID:    row.ChargeEventID.String(),
		BillingSubjectID: row.BillingSubjectID,
		Resolution:       string(row.Resolution),
		FenceToken:       row.FenceToken,
		Attempts:         row.Attempts,
		NextAttemptAt:    row.NextAttemptAt.UTC().Format(rfc3339),
		LastError:        row.LastError,
		DeadLetterReason: row.DeadLetterReason,
		CreatedAt:        row.CreatedAt.UTC().Format(rfc3339),
	}
	if row.DispatchedAt != nil {
		out.DispatchedAt = row.DispatchedAt.UTC().Format(rfc3339)
	}
	if row.DeadLetteredAt != nil {
		out.DeadLetteredAt = row.DeadLetteredAt.UTC().Format(rfc3339)
	}
	if row.ClaimedBy != nil {
		out.ClaimedBy = *row.ClaimedBy
	}
	if row.ClaimUntil != nil {
		out.ClaimUntil = row.ClaimUntil.UTC().Format(rfc3339)
	}
	return out
}

func (h *Handler) Get(c *gin.Context) {
	if h == nil || h.outbox == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "billing settlement is not configured"})
		return
	}
	id, ok := executionID(c)
	if !ok {
		return
	}
	row, err := h.outbox.Get(c.Request.Context(), id)
	if err != nil {
		h.log.Error().Err(err).Str("execution_id", id.String()).
			Msg("could not read a resolution envelope for the operator surface")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read the resolution envelope"})
		return
	}
	if row == nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "no resolution envelope exists for this execution; if the attempt is " +
				"SETTLED this is an AT-I11 inconsistency for the reconciler rather than a " +
				"delivery failure to redrive",
		})
		return
	}
	c.JSON(http.StatusOK, toDTO(*row))
}

type repairRequest struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

func (h *Handler) Repair(c *gin.Context) {
	if h == nil || h.ops == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "billing settlement is not configured"})
		return
	}
	id, ok := executionID(c)
	if !ok {
		return
	}
	var body repairRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	actor := actorOf(c)
	if actor == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "a settlement repair must be attributable to a verified principal",
		})
		return
	}

	err := h.ops.Repair(c.Request.Context(), billingsettle.RepairCommand{
		ExecutionID: id,
		Action:      billingsettle.RepairAction(strings.TrimSpace(body.Action)),
		Actor:       actor,
		Reason:      strings.TrimSpace(body.Reason),
	})
	if err != nil {
		h.answerRepairFailure(c, id, actor, body.Action, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"execution_id": id.String(),
		"action":       body.Action,
		"actor":        actor,
	})
}

func (h *Handler) answerRepairFailure(c *gin.Context, id uuid.UUID, actor, action string, err error) {
	switch {
	case errors.Is(err, billingsettle.ErrRepairInvalid):
		h.log.Warn().Err(err).Str("execution_id", id.String()).Str("actor", actor).
			Str("action", action).Msg("a settlement repair command was not valid")
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, billingsettle.ErrRepairNotFound):
		h.log.Warn().Err(err).Str("execution_id", id.String()).Str("actor", actor).
			Msg("a settlement repair named an execution with no envelope")
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, billingsettle.ErrRepairConflict):
		h.log.Warn().Err(err).Str("execution_id", id.String()).Str("actor", actor).
			Str("action", action).Msg("a settlement repair was refused by the envelope's state")
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		h.log.Error().Err(err).Str("execution_id", id.String()).Str("actor", actor).
			Str("action", action).
			Msg("a settlement repair failed for an infrastructure reason; the resolution is " +
				"still undelivered")
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "the settlement repair could not be applied; retry",
		})
	}
}

func executionID(c *gin.Context) (uuid.UUID, bool) {
	raw := strings.TrimSpace(c.Param("execution_id"))
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "execution_id must be a uuid"})
		return uuid.Nil, false
	}
	return id, true
}

func actorOf(c *gin.Context) string {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok {
		return ""
	}
	if email := strings.TrimSpace(ar.Principal.Email); email != "" {
		return email
	}
	if ar.Principal.ID != 0 {
		return string(ar.Principal.Type) + ":" + strconv.FormatInt(ar.Principal.ID, 10)
	}
	return ""
}

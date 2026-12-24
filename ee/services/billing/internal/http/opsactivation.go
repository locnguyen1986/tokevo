package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
)

type activationRequest struct {
	State       string     `json:"state"`
	EffectiveAt *time.Time `json:"effective_at"`
	Reason      string     `json:"reason"`
	Force       bool       `json:"force"`
}

func (o *OpsAPI) PostWalletActivation(c *gin.Context) {
	if o.Activation == nil {
		writeError(c, billing.ErrInternal("no activation store is wired into the ops surface", nil))
		return
	}
	var req activationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		writeError(c, billing.ErrInvalidRequest("reason is required: an activation change is audited"))
		return
	}
	actor, ok := opsActor(c)
	if !ok {
		writeMissingOpsActor(c)
		return
	}
	subject := c.Param("billingSubjectId")
	w, err := o.Activation.SetActivation(c.Request.Context(), billing.SetActivationCommand{
		SubjectID:   subject,
		State:       billing.ActivationState(strings.ToUpper(strings.TrimSpace(req.State))),
		EffectiveAt: req.EffectiveAt,
		Reason:      req.Reason,
		Actor:       actor,
		Force:       req.Force,
		Now:         o.now(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("billing_subject_id", subject).
		Str("actor", actor).
		Str("state", string(w.ActivationState)).
		Int64("epoch", w.ActivationEpoch).
		Bool("force", req.Force).
		Str("reason", req.Reason).
		Msg("operator changed a wallet's activation state")
	c.JSON(http.StatusOK, gin.H{
		"billing_subject_id": subject,
		"activation_state":   string(w.ActivationState),
		"activation_epoch":   w.ActivationEpoch,
		"effective_at":       w.ActivationEffectiveAt,
		"actor":              actor,
		"as_of":              o.now(),
	})
}
